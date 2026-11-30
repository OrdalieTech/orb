package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/plugins/wake"
)

const wakePoll = 5 * time.Second

// runWakes advances unrouted wakes on this machine until ctx ends: a wake
// whose conversation is open receives it there (as a prompt or follow-up),
// and one whose conversation closed reopens it through host.launch. Routed
// wakes (w.Route != "") belong to `orb chat` and are left untouched.
func (s *Service) runWakes(ctx context.Context, wakes *wake.Scheduler, poll time.Duration) {
	if wakes == nil {
		return
	}
	if poll <= 0 {
		poll = wakePoll
	}
	wakes.Match(func(w wake.Wake) bool { return w.Route == "" })
	for {
		next, err := wakes.Advance(ctx)
		if err != nil && ctx.Err() == nil {
			_, _ = fmt.Fprintln(os.Stderr, "mitosis wake:", err)
		}
		wait := poll
		if !next.IsZero() && err == nil {
			wait = min(wait, max(time.Until(next), time.Second))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// deliverWake sends w.Text() to w.Session on this machine: reusing an open
// Orb (terminal TUI included) or opening a closed conversation through
// host.launch via agent.call. A deleted conversation (not_found) is dropped.
func (s *Service) deliverWake(ctx context.Context, w wake.Wake) error {
	if s.Mitosis == nil || w.Session == "" {
		return nil
	}
	deliverCtx, cancel := context.WithTimeout(ctx, launchWait+30*time.Second)
	defer cancel()
	self := s.Mitosis.PeerID()
	for attempt := range 3 {
		call := mitosis.AgentCall{
			SessionID: w.Session,
			Method:    "prompt",
			Args:      mitosis.JSON(map[string]string{"text": w.Text()}),
		}
		// If the conversation is already attached and mid-turn, queue as a follow-up.
		if raw, err := s.Mitosis.Handle(deliverCtx, self, "conversation.describe", mitosis.JSON(map[string]string{"session_id": w.Session})); err == nil {
			var desc struct {
				Target struct {
					ExecutionID string `json:"execution_id"`
				} `json:"target"`
			}
			if json.Unmarshal(raw, &desc) == nil && desc.Target.ExecutionID != "" {
				call.Method = "follow_up"
				call.Args = mitosis.JSON(map[string]string{"text": w.Text(), "execution_id": desc.Target.ExecutionID})
			}
		}
		_, err := s.Mitosis.Handle(deliverCtx, self, "agent.call", mitosis.JSON(call))
		if err == nil || mitosis.Code(err) == "not_found" {
			return nil
		}
		// A turn started or ended while resolving (or a TUI just attached mid-turn): retry once described.
		if code := mitosis.Code(err); (code == "stale_target" || code == "busy") && attempt < 2 {
			continue
		}
		return err
	}
	return nil
}
