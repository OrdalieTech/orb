package accounts

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// PauseReason is why a provider turned an account down.
type PauseReason string

const (
	// PauseRefused is a sign-in or access the provider no longer accepts; reconnecting ends it.
	PauseRefused PauseReason = "refused"
	// PauseLimit is a usage limit, which ends by itself.
	PauseLimit PauseReason = "limit"
)

// Refusal is a provider turning a request down for a reason that is the account's own, never the
// network's or the provider's. Until is when the provider said to come back, or zero.
type Refusal struct {
	Reason  PauseReason
	Message string
	Until   time.Time
}

// Pause keeps an account that was refused out of use on this device until it is due another try.
type Pause struct {
	Reason  PauseReason `json:"reason"`
	Message string      `json:"message,omitempty"`
	Since   time.Time   `json:"since"`
	Until   time.Time   `json:"until"`
	// Failures counts the waits in a row that no answer has ended; each is longer than the last.
	Failures int `json:"failures"`
}

var pauseWaits = []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour}

func pauseKey(provider, id string) string { return provider + "\x00" + id }

// pause is the account's pause while it lasts.
func (d *document) pause(provider, id string) *Pause {
	if p, ok := d.Paused[pauseKey(provider, id)]; ok && time.Now().Before(p.Until) {
		return &p
	}
	return nil
}

func (d *document) resume(provider, id string) { delete(d.Paused, pauseKey(provider, id)) }

// Pause records a refusal. The account waits until the time the provider gave, else longer each
// time it is refused again once due; a refusal during a wait only starts that wait over, so
// sessions refused together count once.
func (s *Store) Pause(ctx context.Context, provider, id string, refusal Refusal) error {
	return s.update(ctx, func(d *document) error {
		now := time.Now()
		key := pauseKey(provider, id)
		p := Pause{Reason: refusal.Reason, Message: strings.ToValidUTF8(refusal.Message[:min(len(refusal.Message), 300)], ""), Since: now, Until: refusal.Until, Failures: 1}
		if last, ok := d.Paused[key]; ok && last.Reason == refusal.Reason {
			p.Failures = last.Failures
			if !now.Before(last.Until) {
				p.Failures++
			}
		}
		if !p.Until.After(now) {
			p.Until = now.Add(pauseWaits[min(p.Failures, len(pauseWaits))-1])
		}
		if d.Paused == nil {
			d.Paused = map[string]Pause{}
		}
		d.Paused[key] = p
		return nil
	})
}

// Resume forgets an account's refusal once a request sent at sent was answered, unless the refusal
// came later. It writes nothing for an account that has none.
func (s *Store) Resume(ctx context.Context, provider, id string, sent time.Time) error {
	d, err := s.load()
	if err != nil {
		return err
	}
	if p, ok := d.Paused[pauseKey(provider, id)]; !ok || p.Since.After(sent) {
		return nil
	}
	return s.update(ctx, func(d *document) error {
		if !d.Paused[pauseKey(provider, id)].Since.After(sent) {
			d.resume(provider, id)
		}
		return nil
	})
}

// Paused is the account's pause, or nil once it is due another try.
func (s *Store) Paused(provider, id string) (*Pause, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	return d.pause(provider, id), nil
}

// Candidates lists a provider's accounts in the order to try them: the selected one, the others,
// then those paused, the first due first. ambient is as in NextAccount.
func (s *Store) Candidates(ctx context.Context, provider, ambient string) ([]Account, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	list, err := s.providerAccounts(ctx, &d, provider, ambient)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b Account) int {
		if a.Pause != nil && b.Pause != nil {
			return a.Pause.Until.Compare(b.Pause.Until)
		}
		rank := func(a Account) int {
			switch {
			case a.Pause != nil:
				return 2
			case a.Active:
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
	return list, nil
}
