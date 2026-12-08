package mitosis

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	goruntime "runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

type stressInstance struct {
	mu     sync.Mutex
	id     string
	gen    string
	rev    int
	stream *Stream
}

func newStressInstance(id string) *stressInstance {
	return &stressInstance{
		id:     id,
		gen:    "1",
		rev:    1,
		stream: NewStream(512, 1<<20),
	}
}

func (si *stressInstance) push(kind string, payload any) {
	si.mu.Lock()
	si.rev++
	rev := si.rev
	si.mu.Unlock()
	si.stream.Publish(JSON(map[string]any{
		"type":    kind,
		"rev":     rev,
		"payload": payload,
	}))
}

func (si *stressInstance) Close() error { return nil }

func (si *stressInstance) Invoke(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case "instances.describe":
		si.mu.Lock()
		defer si.mu.Unlock()
		return JSON(map[string]any{
			"registration_generation": si.gen,
			"methods":                 []string{"prompt"},
			"target": map[string]any{
				"session_id":       si.id,
				"session_revision": strconv.Itoa(si.rev),
			},
		}), nil
	case "events.subscribe":
		var p struct {
			Params struct {
				Cursor string `json:"cursor"`
			} `json:"params"`
		}
		_ = json.Unmarshal(params, &p)
		cursor := p.Params.Cursor
		evs, err := si.stream.Replay(cursor)
		if err != nil {
			return JSON(map[string]any{
				"events": []Event{},
				"cursor": si.stream.Cursor(),
				"reset":  true,
			}), nil
		}
		if len(evs) == 0 {
			timer := time.NewTimer(50 * time.Millisecond)
			select {
			case <-si.stream.Wait():
				timer.Stop()
				evs, _ = si.stream.Replay(cursor)
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			}
		}
		next := cursor
		if len(evs) > 0 {
			next = evs[len(evs)-1].Cursor
		} else if next == "" {
			next = si.stream.Cursor()
		}
		return JSON(map[string]any{
			"events": evs,
			"cursor": next,
		}), nil
	case "call":
		var req Request
		_ = json.Unmarshal(params, &req)
		si.mu.Lock()
		if req.Call.Expected.Generation != "" && req.Call.Expected.Generation != si.gen {
			si.mu.Unlock()
			return nil, Fail("stale_generation")
		}
		if req.Call.Expected.Revision != "" && req.Call.Expected.Revision != strconv.Itoa(si.rev) {
			si.mu.Unlock()
			return nil, Fail("stale_revision")
		}
		si.rev++
		rev := si.rev
		si.mu.Unlock()
		return JSON(map[string]any{"ok": true, "revision": strconv.Itoa(rev)}), nil
	default:
		return nil, Fail("method_not_found")
	}
}

// TestStressMultiPeerMesh runs a 4-peer isolated loopback TCP mesh with 24 concurrent
// streaming instances, concurrent Peers.Probe under load, and simulated disconnect/reconnect
// with Generation/Revision catch-up.
func TestStressMultiPeerMesh(t *testing.T) {
	const numPeers = 4
	tabsPerPeer := 6 // 24 total instances across 4 peers
	eventsPerTab := 40
	if testing.Short() || goruntime.GOARCH == "wasm" {
		tabsPerPeer = 2
		eventsPerTab = 8
	}

	goruntime.GC()
	var memBefore goruntime.MemStats
	goruntime.ReadMemStats(&memBefore)
	goroutinesBefore := goruntime.NumGoroutine()
	startTotal := time.Now()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	type node struct {
		m         *Mitosis
		peers     *Peers
		ln        net.Listener
		addr      string
		instances []*stressInstance
		instIDs   []string
		creds     []string
	}

	nodes := make([]*node, numPeers)
	for i := range numPeers {
		m, err := Open(&document.Memory{}, true)
		if err != nil {
			t.Fatalf("open peer %d: %v", i, err)
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen peer %d: %v", i, err)
		}
		ps := NewPeers(ctx, m)
		ps.Dial = func(dctx context.Context, _, locator string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(dctx, "tcp", locator)
		}
		n := &node{
			m:     m,
			peers: ps,
			ln:    ln,
			addr:  ln.Addr().String(),
		}
		nodes[i] = n

		// Accept incoming TCP connections for this peer.
		go func(nd *node) {
			for {
				conn, err := nd.ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					_, _, _ = nd.m.Connect(ctx, c, "", true)
				}(conn)
			}
		}(n)

		// Register tabsPerPeer instances on each peer.
		for j := range tabsPerPeer {
			alias := fmt.Sprintf("p%d-tab-%d", i, j)
			inst, cred, err := m.Enroll(alias)
			if err != nil {
				t.Fatalf("enroll %s: %v", alias, err)
			}
			si := newStressInstance(alias)
			gen, err := m.Attach(inst.ID, cred, protocol.NewID(), si)
			if err != nil {
				t.Fatalf("attach %s: %v", alias, err)
			}
			si.gen = gen
			n.instances = append(n.instances, si)
			n.instIDs = append(n.instIDs, inst.ID)
			n.creds = append(n.creds, cred)
		}
	}

	// Wire full mesh: grants + saved peer locators + initial loopback TCP connections.
	for i := range numPeers {
		for j := range numPeers {
			if i == j {
				continue
			}
			if err := nodes[i].m.AddGrant(FullGrant(nodes[j].m.PeerID())); err != nil {
				t.Fatalf("grant %d->%d: %v", i, j, err)
			}
			if err := nodes[i].m.SavePeer(nodes[j].m.PeerID(), nodes[j].addr); err != nil {
				t.Fatalf("save peer %d->%d: %v", i, j, err)
			}
		}
	}

	// Establish initial connections via Peers.Peer.
	var node0Conns []*protocol.Conn
	for i := range numPeers {
		for j := range numPeers {
			if i == j {
				continue
			}
			c, err := nodes[i].peers.Peer(ctx, nodes[j].m.PeerID(), nodes[j].addr)
			if err != nil {
				t.Fatalf("connect %d->%d: %v", i, j, err)
			}
			if i == 0 {
				node0Conns = append(node0Conns, c)
			}
		}
	}

	// Capture initial cursors before streaming starts so consumers see all events.
	initCursors := make([][]string, numPeers)
	for i := range numPeers {
		initCursors[i] = make([]string, tabsPerPeer)
		for j := range tabsPerPeer {
			initCursors[i][j] = nodes[i].instances[j].stream.Cursor()
		}
	}

	// Phase 1: Concurrent streaming across all 24 tabs + concurrent Peers.Probe under load.
	var totalEvents atomic.Int64
	var totalProbes atomic.Int64
	var wg sync.WaitGroup

	// Producer goroutines: push events into all instances.
	for i := range numPeers {
		for _, si := range nodes[i].instances {
			wg.Add(1)
			go func(inst *stressInstance) {
				defer wg.Done()
				for e := range eventsPerTab {
					inst.push("delta", map[string]any{"seq": e, "text": "chunk"})
					time.Sleep(time.Millisecond)
				}
			}(si)
		}
	}

	// Consumer goroutines: each peer reads remote instances from all other peers via Peers.Remote.
	for i := range numPeers {
		for j := range numPeers {
			if i == j {
				continue
			}
			for k, si := range nodes[j].instances {
				wg.Add(1)
				go func(caller *node, targetPeer, targetSession, startCursor string) {
					defer wg.Done()
					cursor := startCursor
					seen := 0
					for seen < eventsPerTab {
						raw, err := caller.peers.Remote(ctx, targetPeer, "events.subscribe", map[string]any{
							"session_id": targetSession,
							"cursor":     cursor,
						})
						if err != nil {
							t.Errorf("events.subscribe %s/%s: %v", targetPeer, targetSession, err)
							return
						}
						var resp struct {
							Events []Event `json:"events"`
							Cursor string  `json:"cursor"`
						}
						if err := json.Unmarshal(raw, &resp); err == nil {
							seen += len(resp.Events)
							totalEvents.Add(int64(len(resp.Events)))
							if resp.Cursor != "" {
								cursor = resp.Cursor
							}
						}
					}
				}(nodes[i], nodes[j].m.PeerID(), si.id, initCursors[j][k])
			}
		}
	}

	// Concurrent Peers.Probe under load.
	probeDone := make(chan struct{})
	var probeWG sync.WaitGroup
	for i := range numPeers {
		probeWG.Add(1)
		go func(nd *node) {
			defer probeWG.Done()
			for {
				select {
				case <-probeDone:
					return
				default:
					pCtx, pCancel := context.WithTimeout(ctx, 500*time.Millisecond)
					nd.peers.Probe(pCtx)
					pCancel()
					totalProbes.Add(1)
					time.Sleep(15 * time.Millisecond)
				}
			}
		}(nodes[i])
	}

	wg.Wait()
	close(probeDone)
	probeWG.Wait()

	// Phase 2: Simulated sleep/disconnect/reconnect + Generation/Revision catch-up.
	catchupStart := time.Now()
	// Drop all active peer connections on node 0.
	for _, c := range node0Conns {
		_ = c.Close()
	}
	time.Sleep(25 * time.Millisecond)

	// Advance Generation on node 1's first instance by re-attaching (simulating restart during disconnect)
	// and push new events to bump Revision.
	inst1 := nodes[1].instances[0]
	inst1ID := nodes[1].instIDs[0]
	nodes[1].m.Detach(inst1ID, inst1.gen)
	newGen, err := nodes[1].m.Attach(inst1ID, nodes[1].creds[0], protocol.NewID(), inst1)
	if err != nil {
		t.Fatalf("re-attach inst1: %v", err)
	}
	inst1.mu.Lock()
	inst1.gen = newGen
	inst1.mu.Unlock()
	for range 5 {
		inst1.push("catchup", map[string]any{"after": "disconnect"})
	}

	// Reconnect node 0 -> node 1 via Peers.Peer and verify stale generation/revision are rejected, then caught up.
	if _, err := nodes[0].peers.Peer(ctx, nodes[1].m.PeerID(), nodes[1].addr); err != nil {
		t.Fatalf("reconnect 0->1: %v", err)
	}
	descRaw, err := nodes[0].peers.Remote(ctx, nodes[1].m.PeerID(), "conversation.describe", map[string]any{
		"session_id": inst1.id,
	})
	if err != nil {
		t.Fatalf("describe after reconnect: %v", err)
	}
	var desc struct {
		Generation string `json:"registration_generation"`
		Target     struct {
			Revision string `json:"session_revision"`
		} `json:"target"`
	}
	if err := json.Unmarshal(descRaw, &desc); err != nil {
		t.Fatalf("unmarshal describe: %v", err)
	}
	if desc.Generation != newGen || desc.Target.Revision == "" {
		t.Fatalf("unexpected gen/rev after reconnect: %+v (want gen=%s)", desc, newGen)
	}
	// Stale generation call must fail.
	_, staleGenErr := nodes[0].peers.Remote(ctx, nodes[1].m.PeerID(), "agent.call", AgentCall{
		SessionID:   inst1.id,
		Method:      "prompt",
		Expected:    Expected{Generation: "1", Revision: desc.Target.Revision},
		OperationID: protocol.NewID(),
		Args:        JSON(map[string]string{"text": "stale-gen"}),
	})
	if staleGenErr == nil {
		t.Fatalf("expected stale_generation error, got nil")
	}
	// Stale revision call must fail.
	_, staleRevErr := nodes[0].peers.Remote(ctx, nodes[1].m.PeerID(), "agent.call", AgentCall{
		SessionID:   inst1.id,
		Method:      "prompt",
		Expected:    Expected{Generation: desc.Generation, Revision: "1"},
		OperationID: protocol.NewID(),
		Args:        JSON(map[string]string{"text": "stale-rev"}),
	})
	if staleRevErr == nil {
		t.Fatalf("expected stale_revision error, got nil")
	}
	// Fresh generation & revision call must succeed.
	if _, err := nodes[0].peers.Remote(ctx, nodes[1].m.PeerID(), "agent.call", AgentCall{
		SessionID:   inst1.id,
		Method:      "prompt",
		Expected:    Expected{Generation: desc.Generation, Revision: desc.Target.Revision},
		OperationID: protocol.NewID(),
		Args:        JSON(map[string]string{"text": "caught-up"}),
	}); err != nil {
		t.Fatalf("fresh gen/rev call failed: %v", err)
	}
	catchupLatency := time.Since(catchupStart)

	// Cleanup and measure goroutine delta & heap.
	cancel()
	for _, n := range nodes {
		_ = n.ln.Close()
		_ = n.m.Close()
	}
	time.Sleep(100 * time.Millisecond)
	goruntime.GC()
	var memAfter goruntime.MemStats
	goruntime.ReadMemStats(&memAfter)
	goroutinesAfter := goruntime.NumGoroutine()

	elapsed := time.Since(startTotal)
	evCount := totalEvents.Load()
	t.Logf("Mesh stress (4 peers, %d tabs): events=%d (%.0f ev/s), probes=%d, catchup=%v, total=%v, goroutines=%d->%d (delta=%+d), totalAlloc=%.2fMB",
		numPeers*tabsPerPeer, evCount, float64(evCount)/elapsed.Seconds(),
		totalProbes.Load(), catchupLatency, elapsed,
		goroutinesBefore, goroutinesAfter, goroutinesAfter-goroutinesBefore,
		float64(memAfter.TotalAlloc-memBefore.TotalAlloc)/(1024*1024))
}
