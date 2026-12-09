package view

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

// signInHost is a machine running sign-ins for an app, as host.login.* do: a start begins one there
// whether its caller still waits or not, and it runs until cancelled or polled to its outcome.
type signInHost struct {
	mu      sync.Mutex
	release chan struct{} // closed, starts answer
	started int
	running []string
	outcome string // what a poll answers: "" waits for news, "done", or "gone" (the machine went away)
}

func (h *signInHost) call(ctx context.Context, method string, params, result any) error {
	var req struct {
		Method string
		Params struct {
			ID string `json:"login_id"`
		}
	}
	_ = json.Unmarshal(mitosis.JSON(params), &req)
	if method != "remote" {
		return mitosis.Fail("unavailable")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch req.Method {
	case "host.login.start":
		h.started++
		id := fmt.Sprint("L", h.started)
		h.running = append(h.running, id)
		h.mu.Unlock()
		select {
		case <-h.release:
		case <-ctx.Done():
			h.mu.Lock()
			return ctx.Err() // the caller stopped waiting: the sign-in runs there all the same
		}
		h.mu.Lock()
		return json.Unmarshal(mitosis.JSON(map[string]string{"login_id": id}), result)
	case "host.login.poll":
		switch h.outcome {
		case "done":
			h.running = slices.DeleteFunc(h.running, func(id string) bool { return id == req.Params.ID })
			return json.Unmarshal([]byte(`{"events":[{"type":"done"}],"cursor":1,"done":true}`), result)
		case "gone":
			return mitosis.Fail("unavailable")
		}
		h.mu.Unlock()
		select {
		case <-time.After(20 * time.Second):
		case <-ctx.Done():
		}
		h.mu.Lock()
		return json.Unmarshal([]byte(`{"events":[],"cursor":0,"done":false}`), result)
	case "host.login.cancel":
		h.running = slices.DeleteFunc(h.running, func(id string) bool { return id == req.Params.ID })
		return nil
	}
	return mitosis.Fail("method_not_found")
}

func (h *signInHost) runs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.running)
}

// opaque hides that ctx is a cancel context, so a context derived from it and never cancelled
// keeps a goroutine waiting on it.
type opaque struct{ context.Context }

func (opaque) Value(any) any { return nil }

func signInApp(ctx context.Context, h *signInHost, emit func(any)) *App {
	return &App{ctx: ctx, self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1),
		machines: []*machine{{id: "me", state: "connected"}}, o: Options{Name: "this phone", Emit: emit, Call: h.call}}
}

// A sign-in cancelled, or replaced by another, before its machine said it started still ends
// there: a machine runs two at once, each for up to a quarter of an hour.
func TestASignInStoppedWhileItStartsEndsOnItsMachine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &signInHost{release: make(chan struct{})}
		a := signInApp(t.Context(), h, func(any) {})
		a.Do([]byte(`{"do":"login","provider":"anthropic","auth":"oauth"}`))
		synctest.Wait()
		a.Do([]byte(`{"do":"login","provider":"openai","auth":"oauth"}`)) // replaces it
		synctest.Wait()
		a.Do([]byte(`{"do":"login.cancel"}`))
		close(h.release)
		synctest.Wait()
		h.mu.Lock()
		started := h.started
		h.mu.Unlock()
		if started != 2 {
			t.Fatalf("%d sign-ins started", started)
		}
		if runs := h.runs(); len(runs) > 0 {
			t.Fatalf("still running on the machine: %v", runs)
		}
	})
}

// However a sign-in ends (done, its machine gone, cancelled mid-poll), nothing it started here
// keeps running.
func TestASignInLeavesNothingRunningHere(t *testing.T) {
	for _, outcome := range []string{"done", "gone", "cancel"} {
		synctest.Test(t, func(t *testing.T) {
			h := &signInHost{release: make(chan struct{}), outcome: outcome}
			close(h.release)
			if outcome == "cancel" {
				h.outcome = ""
			}
			var mu sync.Mutex
			var states []string
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			a := signInApp(opaque{ctx}, h, func(m any) {
				if raw, ok := m.(json.RawMessage); ok && strings.Contains(string(raw), `"t":"state"`) {
					var s struct{ Login *Login }
					_ = json.Unmarshal(raw, &s)
					mu.Lock()
					if s.Login != nil {
						states = append(states, s.Login.State)
					}
					mu.Unlock()
				}
			})
			synctest.Wait()
			a.Do([]byte(`{"do":"login","provider":"anthropic","auth":"oauth"}`))
			time.Sleep(time.Minute) // a quiet poll or three
			if outcome == "cancel" {
				a.Do([]byte(`{"do":"login.cancel"}`))
			}
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			// synctest.Test already fails if any goroutine spawned in this bubble is still alive;
			// also verify no signIn goroutine appears in the stack (ignoring unrelated Go runtime GC goroutines).
			buf := make([]byte, 1<<16)
			stack := string(buf[:runtime.Stack(buf, true)])
			if strings.Contains(stack, "(*signIn).") || strings.Contains(stack, "(*App).signIn") {
				t.Fatalf("%s: sign-in goroutine still running:\n%s", outcome, stack)
			}
			if runs := h.runs(); outcome != "gone" && len(runs) > 0 {
				t.Fatalf("%s: still running on the machine: %v", outcome, runs)
			}
			mu.Lock()
			defer mu.Unlock()
			want := map[string]string{"done": "done", "gone": "failed"}[outcome]
			if want != "" && (len(states) == 0 || states[len(states)-1] != want) {
				t.Fatalf("%s: login states %v", outcome, states)
			}
		})
	}
}

// An Orb that describes its conversation but does not stream it (its four snapshots all taken,
// say) is asked again after a pause, not at once for as long as the tab is open.
func TestATabWhoseStreamFailsBacksOff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var subscribes atomic.Int32
	a := &App{ctx: ctx, self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1),
		machines: []*machine{{id: "peer1", host: "lab", state: "connected"}},
		o: Options{Emit: func(any) {}, Call: func(_ context.Context, method string, params, result any) error {
			var req struct{ Method string }
			_ = json.Unmarshal(mitosis.JSON(params), &req)
			switch req.Method {
			case "conversation.describe":
				return json.Unmarshal([]byte(`{"waits":true,"target":{"session_id":"s1"}}`), result)
			case "events.subscribe":
				subscribes.Add(1)
				return mitosis.Fail("resource_exhausted")
			}
			return mitosis.Fail("unavailable")
		}}}
	a.mu.Lock()
	a.newTab("peer1", "lab", "s1", true).watched = true
	a.mu.Unlock()
	time.Sleep(time.Second)
	if n := subscribes.Load(); n > 3 {
		t.Fatalf("asked %d times in a second", n)
	}
}

// A join cancelled while it claims the invitation stops there, instead of going on to wait for
// the inviter's yes once the claim is through.
func TestAJoinCancelledWhileItClaimsStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		claimed := make(chan struct{})
		var asked atomic.Int32
		replies := make(chan map[string]any, 8)
		a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1),
			o: Options{Emit: func(m any) {
				if r, ok := m.(map[string]any); ok && r["t"] == "reply" {
					replies <- r
				}
			}, Call: func(ctx context.Context, method string, _, _ any) error {
				switch method {
				case "join":
					select {
					case <-claimed:
					case <-ctx.Done():
						return ctx.Err()
					}
				case "remote": // pair.status: the inviter has yet to say yes
					asked.Add(1)
				}
				return nil
			}}}
		inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: mitosis.PeerID(make([]byte, 32)), Token: "secret", Locator: "tc-inviter", Expires: time.Now().Add(10 * time.Minute).Unix()}
		a.Do(mitosis.JSON(map[string]any{"id": "j1", "do": "join", "text": mitosis.InvitationCode(inv)}))
		synctest.Wait()
		a.Do([]byte(`{"do":"join.cancel"}`))
		close(claimed)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		select {
		case r := <-replies:
			if r["error"] != "cancelled" {
				t.Fatalf("join replied %v", r)
			}
		default:
			t.Fatalf("the join still waits, %d times asked", asked.Load())
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if asked.Load() > 0 || a.joining != "" {
			t.Fatalf("asked the inviter %d times, joining %q", asked.Load(), a.joining)
		}
	})
}

// An intent the app waits on is answered even when it does not decode: the app is told what is
// wrong instead of waiting for ever.
func TestAMalformedIntentIsAnswered(t *testing.T) {
	var got []map[string]any
	a := &App{ctx: t.Context(), asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1), o: Options{Emit: func(m any) {
		if r, ok := m.(map[string]any); ok {
			got = append(got, r)
		}
	}}}
	a.Do([]byte(`{"id":"m1","do":"mcp.toggle","name":"linear","on":"yes"}`))
	a.Do([]byte(`{"do":"plugin","name":"x","value":5}`)) // no id: no one waits
	a.Do([]byte(`not json`))
	if len(got) != 1 || got[0]["id"] != "m1" || !strings.HasPrefix(fmt.Sprint(got[0]["error"]), "invalid intent") {
		t.Fatalf("replies %v", got)
	}
}

// hostile answers an app's calls as a broken or malicious machine might: errors, values of the
// wrong shape, pages that never end, events that make no sense. Its long polls wait as Orb's do.
func hostile(ctx context.Context, method string, params, result any) error {
	var req struct {
		Method string
		Params map[string]any
	}
	_ = json.Unmarshal(mitosis.JSON(params), &req)
	answer := func(raw string) error {
		if result == nil {
			return nil
		}
		return json.Unmarshal([]byte(raw), result)
	}
	wait := func(d time.Duration) error {
		select {
		case <-time.After(d):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	switch method {
	case "status":
		return answer(`{"peer_id":"me","peers":["me","peer1","peer1","","x:y:z","` + strings.Repeat("p", 4096) + `"],` +
			`"peer_states":{"peer1":"connected","x:y:z":"blocked"},"group_id":"g","scopes":{"g":["peer1","me"]},` +
			`"pending":[{"invitation_id":"i","claimant":"peer1","status":"pending"},{"status":"pending"}]}`)
	case "invite":
		return answer(`{"invitation_id":"inv","peer_id":"bad","expires":-1}`)
	case "join", "grant", "approve", "block", "stop", "sync":
		return mitosis.Fail("unavailable")
	case "remote":
	default:
		return mitosis.Fail("method_not_found")
	}
	switch req.Method {
	case "mitosis.ping":
		return answer(`{"name":"\u001b[31m` + strings.Repeat("n", 300) + `"}`)
	case "agent.describe":
		return answer(`{"items":[{"session_id":"s1","title":"t","cwd":"/","state":"running"},{"state":"asking"}],"cursor":"again"}`)
	case "host.sessions":
		return answer(`{"host":"","version":"v2","items":[{"session_id":"s2","name":"null","first":"<skill name=\"x\">","cwd":"","modified":-1},{}],"cursor":"again"}`)
	case "conversation.describe":
		return answer(`{"waits":true,"catalog":"c","state":"p","target":{"session_id":"s1","execution_id":"e"},` +
			`"input":{"id":"i1","presentation":{"kind":"questions","data":{"questions":[{"id":"q","question":"?"},{"id":"q2","multi_select":true,"options":[{"label":"a"}]}]}}},` +
			`"models":[{"id":"m","provider":"p","name":"n"},{}],"slots":[{"key":"k","lines":["\u001b[31m"]},{"key":"status:mitosis"}],` +
			`"stats":{"contextUsage":{"percent":1e308},"assistantMessages":-3},"usage":{"windows":[{"resets_at":"0001-01-01T00:00:00Z"}]}}`)
	case "events.subscribe":
		if req.Params["wait"] == true {
			if err := wait(15 * time.Second); err != nil {
				return err
			}
			return answer(`{"cursor":"c2","state":"p","events":[{"data":{"type":"message_update","message":{"role":"assistant","content":"notarray"}}},` +
				`{"data":"junk"},{"data":{"type":"tool_execution_end","toolCallId":"none"}},{"data":{"type":"auto_retry_start","attempt":-1}},{"data":{"type":"agent_end"}}]}`)
		}
		return answer(`{"snapshot_id":"snap","from":-7,"cursor":"c1","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},"junk",` +
			`{"role":"toolResult","toolCallId":"x"},{"role":"assistant","content":[{"type":"toolCall","id":"t","name":"edit","arguments":"nope"}]}],"partial":{"role":"assistant"}}`)
	case "agent.call":
		return answer(`{"session_id":"s1","operation_id":"op","status":"accepted"}`)
	case "operations.get":
		return answer(`{"status":"failed","error":"stale_target","result":"x"}`)
	case "host.login.start":
		return answer(`{"login_id":""}`)
	case "host.login.poll":
		if err := wait(20 * time.Second); err != nil {
			return err
		}
		return answer(`{"events":[{"type":"prompt","kind":"select","options":[{}]},{"type":"auth_url","url":"javascript:alert(1)"},7],"cursor":-5,"done":false}`)
	case "host.update":
		return answer(`{"to":"9.9.9","status":"updated"}`)
	case "host.attach":
		return answer(`{"path":"../../etc/passwd"}`)
	case "pair.status":
		return answer(`{"status":"approved"}`)
	case "host.mcp.list":
		return answer(`{"servers":null,"errors":[""]}`)
	case "host.models":
		return answer(`{"models":[{"default":true},{"model":"m","levels":null}]}`)
	case "host.providers":
		return answer(`{"providers":[{"id":"a","status":{"type":"oauth"}},{"id":""},5,{"id":"a","auth":"api_key"}]}`)
	case "host.accounts":
		return answer(`{"accounts":[{"provider":"a","usage":{"windows":[{"resets_at":"9999-12-31T23:59:59Z"}]}},"x"]}`)
	case "host.accounts.use", "host.models.use":
		return answer(`{"accounts":[{"type":"error","message":"no"}],"models":[{"type":"error","message":"no"}]}`)
	case "host.spread.info":
		return answer(`{"ssh_hosts":"x","clients":null}`)
	case "host.plugins.set", "host.logout":
		return answer(`{"error":"refused"}`)
	}
	return answer(`[]`)
}

// Every intent an app sends, malformed or hostile, over machines answering as hostile does, gets
// its reply without a panic, and nothing it started runs on once the app ends.
func TestEveryIntentSurvivesHostileInput(t *testing.T) {
	// Warm the Go runtime's GC background worker before taking the goroutine baseline so
	// an unrelated runtime worker spawned mid-test is not miscounted as an app leak.
	runtime.GC()
	synctest.Test(t, func(t *testing.T) {
		before := runtime.NumGoroutine()
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: mitosis.PeerID(make([]byte, 32)), Token: "t", Locator: "tc-x", Expires: time.Now().Add(5 * time.Minute).Unix()}
		code := mitosis.InvitationCode(inv)
		var mu sync.Mutex
		replies := map[string]bool{}
		a := New(opaque{ctx}, Options{
			Call:      hostile,
			Run:       func(context.Context, ...string) (string, error) { return "", mitosis.Fail("unavailable") },
			ReadFile:  func(string) ([]byte, error) { return make([]byte, attachPiece+1), nil },
			WriteFile: func(name string, _ []byte) (string, error) { return name, nil },
			Tabs:      []byte(`[{"ID":"T1","Peer":"peer1","Session":"s1","Title":"x"},{"ID":"T2","Peer":"ghost","Session":"s9"},{}]`),
			Names:     []byte(`{"peer1":""}`),
			SaveTabs:  func([]byte) {}, SaveNames: func([]byte) {},
			Name: "this phone", CWD: "/",
			Emit: func(m any) {
				if r, ok := m.(map[string]any); ok && r["t"] == "reply" {
					mu.Lock()
					replies[r["id"].(string)] = true
					mu.Unlock()
				}
			},
		})
		intents := []string{
			`{"do":"hello","budget":-5}`, `{"do":"visible","on":true}`, `{"do":"show","tabs":["T1","nope"]}`,
			`{"do":"open","key":"t:peer1|s2"}`, `{"do":"open","key":"i:s1"}`, `{"do":"open","key":"i:"}`, `{"do":"open","key":"::||"}`,
			`{"do":"start","machine":"peer1","cwd":"/nowhere","text":"/new hi"}`, `{"do":"start","machine":"ghost"}`,
			`{"do":"send","text":"/model"}`, `{"do":"send","text":"/new"}`, `{"do":"send","text":"hello"}`,
			`{"do":"rename","key":"t:peer1|s2","name":"x"}`, `{"do":"rename","machine":"peer1","name":"   "}`, `{"do":"rename","key":"|||"}`,
			`{"do":"delete","key":"t:me|--all"}`, `{"do":"archive","key":"t:peer1|s2","archived":false}`, `{"do":"archive"}`,
			`{"do":"archive","key":"t:peer1|s1"}`, `{"do":"threads.archived"}`, `{"do":"threads.archived","machine":"ghost"}`,
			`{"do":"attach","machine":"peer1","path":"/etc/hostname"}`, `{"do":"attach","machine":"peer1","data":"aGk=","name":"../../x"}`,
			`{"do":"attach","name":"../x","data":"aGk="}`, `{"do":"attach","path":"/tmp/x"}`,
			`{"do":"complete","tab":"nope","text":"@"}`, `{"do":"image","tab":"nope","ref":"x","px":-1}`, `{"do":"complete","tab":"T1","text":"@"}`,
			`{"do":"image","tab":"T1","ref":"../x","px":99999999}`, `{"do":"dirs","cwd":"../../.."}`,
			`{"do":"providers"}`, `{"do":"accounts"}`, `{"do":"account","provider":"","account":""}`, `{"do":"models","machine":"peer1"}`,
			`{"do":"default","name":"/","level":"max"}`, `{"do":"login","provider":"../../x","auth":"oauth","machine":"peer1"}`,
			`{"do":"login.answer","text":"\n\n"}`, `{"do":"update","machine":"peer1"}`, `{"do":"update"}`, `{"do":"invite"}`,
			`{"do":"join","text":"orb-mitosis:v1:!!!"}`, `{"do":"join","text":"` + code + `"}`, `{"do":"invitation","text":""}`,
			`{"do":"invitation","text":"` + code + `"}`, `{"do":"approve"}`, `{"do":"deny"}`, `{"do":"forget","machine":"peer1"}`, `{"do":"restart"}`,
			`{"do":"plugins"}`, `{"do":"plugin","name":"x","key":"k","value":"v"}`, `{"do":"plugin","name":"x"}`, `{"do":"logout","provider":"x"}`,
			`{"do":"mcp"}`, `{"do":"mcp.add","name":"  "}`, `{"do":"mcp.add","name":"n","url":"javascript:x","headers":{"a":"b"},"args":["-rf"]}`,
			`{"do":"mcp.toggle","name":"n"}`, `{"do":"mcp.toggle","name":"n","on":false}`, `{"do":"mcp.remove","name":""}`, `{"do":"mcp.logout","name":"n"}`,
			`{"do":"spread.info"}`, `{"do":"spread.ssh","target":"-oProxyCommand=x"}`, `{"do":"spread.ssh","machine":"peer1","code":"x"}`,
			`{"do":"send","tab":"T1","text":"/new next"}`, `{"do":"send","tab":"T1","text":"/compact focus"}`, `{"do":"send","tab":"T1","text":"/name n"}`,
			`{"do":"send","tab":"T1","text":"/copy"}`, `{"do":"send","tab":"T1","text":"! "}`, `{"do":"send","tab":"T1","text":"!ls"}`,
			`{"do":"send","tab":"T1","text":"/sessions"}`, `{"do":"send","tab":"T1","text":"hi"}`, `{"do":"send","tab":"T2","text":"wake"}`,
			`{"do":"steer","tab":"T1","text":"s"}`, `{"do":"abort","tab":"T1"}`, `{"do":"answer","tab":"T1","value":"a","ticked":["a","zz"]}`,
			`{"do":"answer","tab":"T1","value":"b"}`, `{"do":"answer","tab":"T1","value":"c"}`, `{"do":"answer","tab":"T1"}`,
			`{"do":"model","tab":"T1","name":"/"}`, `{"do":"thinking","tab":"T1","name":"high"}`, `{"do":"rename","tab":"T1","name":""}`,
			`{"do":"earlier","tab":"T1"}`, `{"do":"move","tab":"T1","to":-99}`, `{"do":"move","tab":"T2","to":99}`, `{"do":"detail","tab":"T1","key":"x"}`,
			`{"do":"steer","tab":"nope"}`, `{"do":"abort"}`, `{"do":"nonsense"}`, `{"do":""}`, `{"tab":5}`, `{"do":"login.cancel"}`, `{"do":"login.cancel"}`,
			`{"do":"join.cancel"}`, `{"do":"visible","on":false}`, `{"do":"close","tab":"T2"}`, `{"do":"close","tab":"T2"}`,
		}
		for i, in := range intents {
			time.Sleep(time.Second) // as typed, some answered in between
			a.Do([]byte(strings.Replace(in, "{", fmt.Sprintf(`{"id":"i%d",`, i), 1)))
		}
		time.Sleep(2 * time.Minute) // the slowest, a spread over SSH, waits 100 s at most
		synctest.Wait()
		mu.Lock()
		for i, in := range intents {
			if !replies[fmt.Sprint("i", i)] {
				t.Errorf("no reply to %s", in)
			}
		}
		mu.Unlock()
		stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := runtime.NumGoroutine(); n > before {
			buf := make([]byte, 1<<20)
			stack := buf[:runtime.Stack(buf, true)]
			// Go 1.27's NumGoroutine can transiently include a runtime system worker that is
			// not a user goroutine; fail whenever any actual user goroutine remains above baseline.
			live := strings.Count(string(stack), "\ngoroutine ") + 1
			if live > before {
				t.Fatalf("%d goroutines before the app, %d live after it ended\n%s", before, live, stack)
			}
		}
	})
}

// A join cancelled and followed by another within its second between asks ends without touching
// the new one: it neither clears its state nor pairs the old code once that inviter says yes.
func TestAStaleJoinTouchesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := mitosis.Invitation{ID: protocol.NewID(), PeerID: mitosis.PeerID(make([]byte, 32)), Token: "a", Locator: "tc-a", Expires: time.Now().Add(10 * time.Minute).Unix()}
		next := old
		next.ID, next.PeerID, next.Token = protocol.NewID(), mitosis.PeerID(append(make([]byte, 31), 1)), "b"
		var mu sync.Mutex
		var cancelled bool
		var granted []string
		replies := map[string]any{}
		a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1),
			o: Options{Emit: func(m any) {
				if r, ok := m.(map[string]any); ok && r["t"] == "reply" {
					mu.Lock()
					replies[r["id"].(string)] = r["error"]
					mu.Unlock()
				}
			}, Call: func(_ context.Context, method string, params, result any) error {
				var req struct {
					PeerID    string `json:"peer_id"`
					Principal struct {
						PeerID string `json:"peer_id"`
					}
				}
				_ = json.Unmarshal(mitosis.JSON(params), &req)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case method == "grant":
					granted = append(granted, req.Principal.PeerID)
				case method == "remote" && req.PeerID == old.PeerID && cancelled: // its inviter says yes, too late
					return json.Unmarshal([]byte(`{"status":"approved"}`), result)
				case method == "remote":
					return json.Unmarshal([]byte(`{"status":"pending"}`), result)
				}
				return nil
			}}}
		a.Do(mitosis.JSON(map[string]any{"id": "old", "do": "join", "text": mitosis.InvitationCode(old)}))
		time.Sleep(1500 * time.Millisecond)
		mu.Lock()
		cancelled = true
		mu.Unlock()
		a.Do([]byte(`{"do":"join.cancel"}`))
		a.Do(mitosis.JSON(map[string]any{"id": "next", "do": "join", "text": mitosis.InvitationCode(next)}))
		time.Sleep(5 * time.Second)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(granted) > 0 || a.joining != "waiting" || replies["old"] != "cancelled" {
			t.Fatalf("granted %v, joining %q, replies %v", granted, a.joining, replies)
		}
	})
}

// The short code the terminal prints reads in an app as the full one does, through its host; a
// preview of it does not use up the one fetch it offers before the join.
func TestAShortCodeIsReadThroughTheHost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: mitosis.PeerID(make([]byte, 32)), Token: "t", Locator: "tc-x", Expires: time.Now().Add(10 * time.Minute).Unix()}
		var mu sync.Mutex
		fetches := 0
		var claimed string
		replies := map[string]json.RawMessage{}
		a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1), o: Options{
			FetchCode: func(_ context.Context, text string) (string, bool, error) {
				if text != "ABCD-EFGH-JKMN" {
					return "", false, nil
				}
				mu.Lock()
				defer mu.Unlock()
				if fetches++; fetches > 1 {
					return "", true, mitosis.Fail("no Orb offers this code")
				}
				return mitosis.InvitationCode(inv), true, nil
			},
			Emit: func(m any) {
				if r, ok := m.(map[string]any); ok && r["t"] == "reply" {
					mu.Lock()
					replies[r["id"].(string)] = mitosis.JSON(r)
					mu.Unlock()
				}
			},
			Call: func(_ context.Context, method string, params, _ any) error {
				if method == "join" {
					var p mitosis.Invitation
					_ = json.Unmarshal(mitosis.JSON(params), &p)
					mu.Lock()
					claimed = p.ID
					mu.Unlock()
				}
				return mitosis.Fail("unavailable")
			}}}
		a.Do([]byte(`{"id":"preview","do":"invitation","text":" ABCD-EFGH-JKMN\n"}`))
		synctest.Wait()
		a.Do([]byte(`{"id":"join","do":"join","text":"ABCD-EFGH-JKMN"}`))
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(string(replies["preview"]), inv.PeerID) || claimed != inv.ID || fetches != 1 {
			t.Fatalf("preview %s, claimed %q, %d fetches", replies["preview"], claimed, fetches)
		}
	})
}

// A join.cancel sent while a short code is being fetched stops the join: the code is never claimed.
func TestAJoinCancelledWhileItsShortCodeIsFetchedStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inv := mitosis.Invitation{ID: protocol.NewID(), PeerID: mitosis.PeerID(make([]byte, 32)), Token: "t", Locator: "tc-x", Expires: time.Now().Add(10 * time.Minute).Unix()}
		var mu sync.Mutex
		claimed := false
		release := make(chan struct{})
		a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1), o: Options{
			FetchCode: func(ctx context.Context, text string) (string, bool, error) {
				<-release
				return mitosis.InvitationCode(inv), true, nil
			},
			Emit: func(any) {},
			Call: func(_ context.Context, method string, _, _ any) error {
				if method == "join" {
					mu.Lock()
					claimed = true
					mu.Unlock()
				}
				return mitosis.Fail("unavailable")
			}}}
		a.Do([]byte(`{"id":"join","do":"join","text":"ABCD-EFGH-JKMN"}`))
		synctest.Wait()
		a.Do([]byte(`{"do":"join.cancel"}`))
		synctest.Wait()
		close(release)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if claimed {
			t.Fatal("a join cancelled while its short code was fetched still claimed the code")
		}
	})
}

func TestMachineHueOverrideAndEightDistinctAutoHues(t *testing.T) {
	var saved []byte
	a := &App{
		ctx:        t.Context(),
		self:       "self",
		asked:      map[*tab]bool{},
		refreshNow: make(chan struct{}, 1),
		o: Options{
			Emit:     func(any) {},
			SaveHues: func(b []byte) { saved = append([]byte(nil), b...) },
		},
	}
	a.machines = []*machine{{id: "self"}}
	for i := range 8 {
		a.machines = append(a.machines, &machine{id: "peer-" + string(rune('a'+i))})
	}
	// All 8 peers get 8 distinct hues in 1..HueCount.
	initial := hues(a.machines, a.self, nil)
	seen := map[int]bool{}
	for _, m := range a.machines {
		if m.id == a.self {
			continue
		}
		h := initial[m.id]
		if h < 1 || h > HueCount || seen[h] {
			t.Fatalf("duplicate or invalid auto hue %d for %s (all=%v)", h, m.id, initial)
		}
		seen[h] = true
	}

	// Explicit hue intent persists and pins a machine (even self) without auto peers colliding.
	a.Do([]byte(`{"do":"hue","machine":"peer-a","hue":5}`))
	if a.hues["peer-a"] != 5 || len(saved) == 0 {
		t.Fatalf("hue override not saved: hues=%v saved=%s", a.hues, saved)
	}
	over := hues(a.machines, a.self, a.hues)
	if over["peer-a"] != 5 {
		t.Fatalf("peer-a hue = %d, want 5", over["peer-a"])
	}
	// Reset with hue=0 restores auto.
	a.Do([]byte(`{"do":"hue","machine":"peer-a","hue":0}`))
	if _, ok := a.hues["peer-a"]; ok {
		t.Fatalf("hue=0 did not clear override: %v", a.hues)
	}
}

func TestEditBranchAndFSIntents(t *testing.T) {
	type recorded struct {
		peer, method string
		params       map[string]any
	}
	var (
		mu    sync.Mutex
		calls []recorded
	)
	replies := make(chan map[string]any, 16)
	a := &App{
		ctx:  t.Context(),
		self: "self-peer",
		o: Options{
			Call: func(ctx context.Context, method string, params, result any) error {
				if method != "remote" {
					return mitosis.Fail("unavailable")
				}
				var req struct {
					PeerID string         `json:"peer_id"`
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				_ = json.Unmarshal(mitosis.JSON(params), &req)
				mu.Lock()
				calls = append(calls, recorded{peer: req.PeerID, method: req.Method, params: req.Params})
				mu.Unlock()
				switch req.Method {
				case "agent.call":
					return json.Unmarshal([]byte(`{"session_id":"s1","operation_id":"op1","status":"succeeded"}`), result)
				case "host.fs.list", "host.fs.read", "host.fs.write", "host.fs.delete":
					return json.Unmarshal([]byte(`{"ok":true}`), result)
				}
				return nil
			},
			Emit: func(msg any) {
				if m, ok := msg.(map[string]any); ok && m["t"] == "reply" {
					replies <- m
				}
			},
		},
	}
	tb := &tab{
		a:       a,
		Tab:     Tab{ID: "t1", Peer: "peer-1"},
		session: "s1",
		wake:    make(chan struct{}, 1),
	}
	tb.info.Generation = "1"
	tb.info.Target.Session = "s1"
	tb.info.Target.Revision = "r1"
	a.tabs = []*tab{tb}

	send := func(body string) map[string]any {
		t.Helper()
		a.Do([]byte(body))
		select {
		case r := <-replies:
			return r
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for reply to %s", body)
			return nil
		}
	}

	// edit & branch intents.
	if r := send(`{"id":"1","do":"edit","tab":"t1","entry_id":"e1","text":"updated"}`); r["error"] != nil {
		t.Fatalf("edit failed: %v", r)
	}
	if r := send(`{"id":"2","do":"branch","tab":"t1","entry_id":"e2"}`); r["error"] != nil {
		t.Fatalf("branch failed: %v", r)
	}

	// fs.* intents: remote peer.
	if r := send(`{"id":"3","do":"fs.list","machine":"peer-1","path":"/tmp"}`); r["error"] != nil {
		t.Fatalf("fs.list remote failed: %v", r)
	}
	if r := send(`{"id":"4","do":"fs.read","machine":"peer-1","path":"/tmp/a"}`); r["error"] != nil {
		t.Fatalf("fs.read remote failed: %v", r)
	}
	if r := send(`{"id":"5","do":"fs.write","machine":"peer-1","path":"/tmp/a","content":"hi","mod_time":42}`); r["error"] != nil {
		t.Fatalf("fs.write remote failed: %v", r)
	}
	if r := send(`{"id":"6","do":"fs.delete","machine":"peer-1","path":"/tmp/a"}`); r["error"] == nil {
		t.Fatalf("expected fs.delete on remote peer to fail")
	}

	// fs.* intents: mitosis shared scope (routes to self with scope="shared").
	if r := send(`{"id":"7","do":"fs.list","machine":"mitosis","path":"/"}`); r["error"] != nil {
		t.Fatalf("fs.list mitosis failed: %v", r)
	}
	if r := send(`{"id":"8","do":"fs.read","machine":"mitosis","path":"/a"}`); r["error"] != nil {
		t.Fatalf("fs.read mitosis failed: %v", r)
	}
	if r := send(`{"id":"9","do":"fs.write","machine":"mitosis","path":"/a","content":"x","binary":true,"mod_time":99}`); r["error"] != nil {
		t.Fatalf("fs.write mitosis failed: %v", r)
	}
	if r := send(`{"id":"10","do":"fs.delete","machine":"mitosis","path":"/a"}`); r["error"] != nil {
		t.Fatalf("fs.delete mitosis failed: %v", r)
	}
	if r := send(`{"id":"11","do":"fs.find","machine":"peer-1","path":"/tmp","query":"foo","limit":15}`); r["error"] != nil {
		t.Fatalf("fs.find remote failed: %v", r)
	}
	if r := send(`{"id":"12","do":"fs.find","machine":"mitosis","path":"","query":"bar","limit":20}`); r["error"] != nil {
		t.Fatalf("fs.find mitosis failed: %v", r)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) < 11 {
		t.Fatalf("expected at least 11 RPC calls, got %d: %+v", len(calls), calls)
	}
	if calls[0].method != "agent.call" || calls[0].params["method"] != "session.edit" {
		t.Fatalf("call[0] = %+v, want session.edit", calls[0])
	}
	if calls[1].method != "agent.call" || calls[1].params["method"] != "session.branch" {
		t.Fatalf("call[1] = %+v, want session.branch", calls[1])
	}
	if calls[2].peer != "peer-1" || calls[2].method != "host.fs.list" || calls[2].params["scope"] != nil {
		t.Fatalf("call[2] = %+v, want peer-1 host.fs.list without scope", calls[2])
	}
	if calls[4].peer != "peer-1" || calls[4].method != "host.fs.write" || calls[4].params["expected_mod_time"] != float64(42) {
		t.Fatalf("call[4] = %+v, want peer-1 host.fs.write with expected_mod_time=42", calls[4])
	}
	if calls[5].peer != "self-peer" || calls[5].method != "host.fs.list" || calls[5].params["scope"] != "shared" {
		t.Fatalf("call[5] = %+v, want self-peer host.fs.list scope=shared", calls[5])
	}
	if calls[8].peer != "self-peer" || calls[8].method != "host.fs.delete" || calls[8].params["scope"] != "shared" {
		t.Fatalf("call[8] = %+v, want self-peer host.fs.delete scope=shared", calls[8])
	}
	if calls[9].peer != "peer-1" || calls[9].method != "host.fs.find" || calls[9].params["scope"] != nil || calls[9].params["query"] != "foo" || calls[9].params["limit"] != float64(15) {
		t.Fatalf("call[9] = %+v, want peer-1 host.fs.find", calls[9])
	}
	if calls[10].peer != "self-peer" || calls[10].method != "host.fs.find" || calls[10].params["scope"] != "shared" || calls[10].params["query"] != "bar" || calls[10].params["limit"] != float64(20) {
		t.Fatalf("call[10] = %+v, want self-peer host.fs.find scope=shared", calls[10])
	}
}

func TestVersionCheckIntent(t *testing.T) {
	replies := make(chan map[string]any, 8)
	var latestVer string
	var mu sync.Mutex
	a := &App{
		ctx:  context.Background(),
		self: "self-peer",
		o: Options{
			Latest: func(context.Context) string {
				mu.Lock()
				defer mu.Unlock()
				return latestVer
			},
			Emit: func(v any) {
				if m, ok := v.(map[string]any); ok && m["t"] == "reply" {
					replies <- m
				}
			},
		},
	}

	mu.Lock()
	latestVer = "0.32.0"
	mu.Unlock()
	a.Do([]byte(`{"id":"v1","do":"version.check"}`))
	select {
	case rep := <-replies:
		res, _ := rep["result"].(map[string]string)
		if res["latest"] != "0.32.0" {
			t.Fatalf("version.check reply = %#v, want 0.32.0", rep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for version.check reply")
	}
	a.mu.Lock()
	got := a.latest
	a.mu.Unlock()
	if got != "0.32.0" {
		t.Fatalf("a.latest = %q, want 0.32.0", got)
	}
}
