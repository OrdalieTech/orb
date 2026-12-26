package rpc_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/rpc"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
)

// A command waiting for the user during a run holds nothing the client sends to that run; the others run
// in the order they were sent.
func TestRPCSteersPastACommandsDialog(t *testing.T) {
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	steered, marks, wanted := make(chan struct{}), "", ""
	first := faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		select {
		case <-steered:
			return faux.AssistantMessage("ok"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	provider.SetResponses([]faux.ResponseStep{first, faux.AssistantMessage("faster")})
	send, frames := serve(t, provider, func(api extensions.API) error {
		api.RegisterCommand("ask", extensions.Command{Handler: func(ctx context.Context, _ string, session extensions.CommandContext) error {
			_, _ = session.UI().Confirm(ctx, "Sure?", "Sure?", nil)
			return nil
		}})
		api.RegisterCommand("mark", extensions.Command{Handler: func(_ context.Context, args string, _ extensions.CommandContext) error {
			marks += args
			return nil
		}})
		return nil
	})
	send(`{"id":"p","type":"prompt","message":"work"}`)
	for {
		select {
		case line := <-frames:
			switch {
			case strings.Contains(line, `"type":"agent_start"`):
				for range 100 {
					wanted += "ab"
					send(`{"type":"prompt","message":"/mark a"}` + "\n" + `{"type":"prompt","message":"/mark b"}`)
				}
				send(`{"id":"ask","type":"prompt","message":"/ask"}`)
			case strings.Contains(line, `"method":"confirm"`):
				send(`{"id":"s","type":"steer","message":"faster"}`)
			case strings.Contains(line, `"id":"s"`):
				close(steered)
				if marks != wanted {
					t.Fatalf("commands ran in the order %s", marks)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the steer is unanswered while the dialog waits")
		}
	}
}

// An abort is answered once the run and those asked for as it ended are over, whatever the command that
// opened them still does: the client's next prompt then runs.
func TestRPCAnswersAnAbortOnceTheRunsAreOver(t *testing.T) {
	for _, name := range []string{"between runs", "in a dialog"} {
		t.Run(name, func(t *testing.T) {
			var opened, ended int
			provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
			provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.AssistantMessage("two"), faux.AssistantMessage("three")})
			send, frames := serve(t, provider, func(api extensions.API) error {
				open := func(ctx context.Context) error {
					opened++
					return api.SendUserMessage(ctx, ai.NewUserText(fmt.Sprint("run ", opened)), nil)
				}
				api.RegisterCommand("go", extensions.Command{Handler: func(ctx context.Context, _ string, session extensions.CommandContext) error {
					err := open(ctx)
					if name == "in a dialog" {
						_, _ = session.UI().Confirm(ctx, "Apply?", "Apply?", nil)
					}
					return err
				}})
				api.On(extensions.EventAgentSettled, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
					if name == "in a dialog" || opened == 2 {
						return nil, nil
					}
					time.Sleep(20 * time.Millisecond)
					return nil, open(ctx)
				})
				return nil
			})
			send(`{"id":"go","type":"prompt","message":"/go"}`)
			for {
				select {
				case line := <-frames:
					switch {
					case strings.Contains(line, `"type":"agent_end"`):
						if ended++; ended == 1 && name == "between runs" {
							send(`{"id":"abort","type":"abort"}`)
						}
					case strings.Contains(line, `"method":"confirm"`):
						send(`{"id":"abort","type":"abort"}`)
					case strings.Contains(line, `"id":"abort"`):
						if name == "in a dialog" {
							return
						}
						send(`{"id":"after","type":"prompt","message":"after"}`)
					case strings.Contains(line, `"after"`) && strings.Contains(line, `"message_end"`):
						if ended != 2 {
							t.Fatalf("the prompt sent after the abort was answered ran after %d runs", ended)
						}
						return
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("nothing more came after %d runs", ended)
				}
			}
		})
	}
}

// serve runs an RPC server on provider with plugin until the test ends; frames are its output lines.
func serve(t *testing.T, provider *faux.Provider, plugin extensions.Factory) (send func(string), frames <-chan string) {
	t.Helper()
	host, err := rpc.NewRuntimeHost(t.Context(), newPipeRuntimeWith(t, provider, plugin), true)
	if err != nil {
		t.Fatal(err)
	}
	commands, input := io.Pipe()
	reader, output := io.Pipe()
	go func() {
		rpc.Serve(context.Background(), host, rpc.Options{Input: commands, Output: output})
		_ = output.Close()
	}()
	lines, done := make(chan string), make(chan struct{})
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-done:
			}
		}
	}()
	t.Cleanup(func() {
		_ = input.Close()
		close(done)
	})
	return func(frame string) {
		if _, err := io.WriteString(input, frame+"\n"); err != nil {
			t.Error(err)
		}
	}, lines
}

// A command that keeps opening runs returns only once they are over. The client is answered as the first
// one starts, can write to the run under way, even right as one ends, and can stop it with another command.
func TestRPCReachesTheRunsACommandOpens(t *testing.T) {
	const runs = 200
	var opened atomic.Int32
	var halted atomic.Bool
	loop := func(api extensions.API) error {
		open := func(ctx context.Context) error {
			return api.SendUserMessage(ctx, ai.NewUserText(fmt.Sprint("run ", opened.Add(1))), nil)
		}
		api.RegisterCommand("loop", extensions.Command{Handler: func(ctx context.Context, _ string, _ extensions.CommandContext) error { return open(ctx) }})
		api.RegisterCommand("halt", extensions.Command{Handler: func(_ context.Context, _ string, session extensions.CommandContext) error {
			halted.Store(true)
			session.Abort()
			return nil
		}})
		api.On(extensions.EventAgentSettled, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if halted.Load() || opened.Load() == runs {
				return nil, nil
			}
			return nil, open(ctx)
		})
		return nil
	}
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	reply := faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		select {
		case <-time.After(20 * time.Millisecond):
			return faux.AssistantMessage("ok"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	steps := make([]faux.ResponseStep, 2*runs)
	for i := range steps {
		steps[i] = reply
	}
	provider.SetResponses(steps)
	send, frames := serve(t, provider, loop)
	send(`{"id":"loop","type":"prompt","message":"/loop"}`)
	answeredAt, ended := map[string]int32{}, 0
	for settled := false; !settled; {
		line := <-frames
		switch {
		case strings.Contains(line, `"type":"response"`):
			for _, id := range []string{"loop", "note", "halt"} {
				if strings.Contains(line, `"id":"`+id+`"`) && strings.Contains(line, `"success":true`) {
					answeredAt[id] = opened.Load()
				}
			}
		case strings.Contains(line, `"type":"agent_end"`):
			if ended++; ended == 2 {
				go send(`{"id":"note","type":"prompt","message":"a note","streamingBehavior":"followUp"}`)
			}
		case strings.Contains(line, `"a note"`) && strings.Contains(line, `"message_end"`):
			go send(`{"id":"halt","type":"prompt","message":"/halt"}`)
		case strings.Contains(line, `"type":"agent_settled"`) && (halted.Load() || opened.Load() == runs):
			settled = true
		}
	}
	if answeredAt["loop"] == 0 || answeredAt["loop"] > 2 || answeredAt["note"] == 0 || answeredAt["halt"] == 0 || opened.Load() == runs {
		t.Fatalf("answered during runs %v of %d", answeredAt, opened.Load())
	}
}
