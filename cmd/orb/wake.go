package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/filelock"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/plugins/wake"
)

// wakeDocument returns the shared wake store for this machine: the native
// SQLite document when native state is open (matching `orb chat` and the
// Mitosis daemon), or a locked file in agentDir otherwise.
func wakeDocument(state *native.State, agentDir string) document.Document {
	path := filepath.Join(agentDir, "wake.json")
	if state != nil {
		return state.Document(path)
	}
	return filelock.File{Path: path, Perm: 0o600, Atomic: true}
}

// newLocalWake creates a wake scheduler backed by this machine's wake store.
// Delivery for closed sessions belongs to the Mitosis daemon (or `orb chat`),
// so deliver is nil here: open sessions receive their own wakes in-process.
func newLocalWake(state *native.State, agentDir string) *wake.Scheduler {
	if state == nil && agentDir == "" {
		return nil
	}
	if agentDir == "" {
		agentDir = state.AgentDir
	}
	return wake.New(wake.InDocument(wakeDocument(state, agentDir)), time.Now, nil)
}

// runLiveWakes advances wakes for sessions open in this process until ctx ends.
// Scheduling or cancelling a wake nudges the timer immediately; when nothing
// is due it sleeps quietly rather than polling.
func runLiveWakes(ctx context.Context, s *wake.Scheduler) {
	if s == nil {
		return
	}
	nudge := make(chan struct{}, 1)
	s.OnChange(func(time.Time) {
		select {
		case nudge <- struct{}{}:
		default:
		}
	})
	defer s.OnChange(nil)
	for {
		next, err := s.Advance(ctx)
		wait := time.Minute
		if !next.IsZero() && err == nil {
			wait = min(wait, max(time.Until(next), time.Second))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-nudge:
			timer.Stop()
		case <-timer.C:
		}
	}
}
