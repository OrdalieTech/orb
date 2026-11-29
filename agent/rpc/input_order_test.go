package rpc_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/rpc"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
)

// TestRPCInputKeepsSendOrder sends bursts of prompt, steer and follow_up
// frames and asserts the session takes them in the order they were sent, as
// upstream's single-threaded command loop does.
func TestRPCInputKeepsSendOrder(t *testing.T) {
	t.Run("queued while running", func(t *testing.T) {
		var burst, want []string
		for i := 1; i <= 8; i++ {
			burst = append(burst, fmt.Sprintf(`{"id":"f%d","type":"follow_up","message":"f%d"}`, i, i))
		}
		for i := 1; i <= 8; i++ {
			burst = append(burst, fmt.Sprintf(`{"id":"s%d","type":"steer","message":"s%d"}`, i, i))
			want = append(want, fmt.Sprintf("s%d", i))
		}
		for i := 1; i <= 8; i++ {
			want = append(want, fmt.Sprintf("f%d", i))
		}
		got := runInputBurst(t, true, burst)
		if want = append([]string{"start"}, want...); !slices.Equal(got, want) {
			t.Fatalf("user messages = %v, want %v", got, want)
		}
	})
	t.Run("sent while idle", func(t *testing.T) {
		burst := []string{`{"id":"p1","type":"prompt","message":"p1"}`, `{"id":"s1","type":"steer","message":"s1"}`}
		want := []string{"p1", "s1"}
		for i := 2; i <= 8; i++ {
			burst = append(burst, fmt.Sprintf(`{"id":"p%d","type":"prompt","message":"p%d","streamingBehavior":"followUp"}`, i, i))
			want = append(want, fmt.Sprintf("p%d", i))
		}
		if got := runInputBurst(t, false, burst); !slices.Equal(got, want) {
			t.Fatalf("user messages = %v, want %v", got, want)
		}
	})
}

// runInputBurst writes burst in one write (after a running "start" prompt when
// running is set), lets the first model call finish once every command has
// been answered, and returns the user messages the run took.
func runInputBurst(t *testing.T, running bool, burst []string) []string {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	var enter sync.Once
	provider := faux.New(faux.Options{API: "faux", Provider: "faux", TokenSize: faux.FixedTokenSize(4), Now: func() int64 { return fixedNow }})
	steps := []faux.ResponseStep{faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		enter.Do(func() { close(entered) })
		select {
		case <-release:
			return faux.AssistantMessage("first"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})}
	for range 2 * len(burst) {
		steps = append(steps, faux.AssistantMessage("ok"))
	}
	provider.SetResponses(steps)
	host, err := rpc.NewRuntimeHost(context.Background(), newPipeRuntimeWith(t, provider), true)
	if err != nil {
		t.Fatal(err)
	}
	commandReader, commandWriter := io.Pipe()
	frameReader, frameWriter := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- rpc.Serve(context.Background(), host, rpc.Options{Input: commandReader, Output: frameWriter})
		_ = frameWriter.Close()
	}()
	frames := make(chan []byte)
	go func() {
		defer close(frames)
		scanner := bufio.NewScanner(frameReader)
		for scanner.Scan() {
			frames <- append([]byte(nil), scanner.Bytes()...)
		}
	}()
	t.Cleanup(func() {
		_ = commandWriter.Close()
		for range frames {
		}
		<-done
	})
	send := func(text string) {
		t.Helper()
		if _, err := io.WriteString(commandWriter, text); err != nil {
			t.Fatal(err)
		}
	}
	var users []string
	var answered int
	settled := false
	// read handles one frame, collecting user messages, answered commands and
	// the run's end; with a non-nil until it returns false once until closes.
	read := func(until <-chan struct{}) bool {
		t.Helper()
		var frame []byte
		select {
		case frame = <-frames:
		case <-until:
			return false
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out; user messages so far %v", users)
		}
		var header struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Success bool   `json:"success"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(frame, &header); err != nil {
			t.Fatalf("frame %s: %v", frame, err)
		}
		switch header.Type {
		case "response":
			if !header.Success {
				t.Fatalf("command failed: %s", frame)
			}
			if header.ID != "start" {
				answered++
			}
		case "message_end":
			var content []struct {
				Text string `json:"text"`
			}
			if header.Message.Role == "user" && json.Unmarshal(header.Message.Content, &content) == nil && len(content) > 0 {
				users = append(users, content[0].Text)
			}
		case string(agent.EventAgentSettled):
			settled = true
		}
		return true
	}
	if running {
		send(`{"id":"start","type":"prompt","message":"start"}` + "\n")
		for read(entered) {
		}
	}
	send(strings.Join(burst, "\n") + "\n")
	for answered < len(burst) {
		read(nil)
	}
	close(release)
	for !settled {
		read(nil)
	}
	return users
}
