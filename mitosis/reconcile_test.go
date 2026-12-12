package mitosis

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/mitosis/protocol"
)

func TestCancelOneReadKeepsOtherCallsOnTheChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, host := newBenchMitosis(t), newBenchMitosis(t)
		if err := host.AddGrant(FullGrant(client.PeerID())); err != nil {
			t.Fatal(err)
		}
		release := make(chan struct{})
		host.SetHost(func(context.Context, Principal, string, json.RawMessage) (json.RawMessage, error) {
			<-release
			return JSON(struct{}{}), nil
		})
		x, y := net.Pipe()
		go func() { _, _, _ = host.Connect(t.Context(), y, "", true) }()
		c, _, err := client.Connect(t.Context(), x, host.PeerID(), false)
		if err != nil {
			t.Fatal(err)
		}
		ps := NewPeers(t.Context(), client)
		ctx, cancel := context.WithCancel(t.Context())
		poll, other := make(chan error, 1), make(chan error, 1)
		go func() { _, err := ps.Remote(ctx, host.PeerID(), "host.login.poll", struct{}{}); poll <- err }()
		go func() { _, err := ps.Remote(t.Context(), host.PeerID(), "host.sessions", struct{}{}); other <- err }()
		synctest.Wait()
		cancel()
		err = <-poll
		close(release)
		if err == nil {
			t.Error("cancelled call succeeded")
		}
		if err := <-other; err != nil || c != client.Connection(host.PeerID()) {
			t.Fatalf("other read lost its channel: %v", err)
		}
	})
}

func TestReconcileDoesNotAcknowledgeAConcurrentRevision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b, c := newBenchMitosis(t), newBenchMitosis(t), newBenchMitosis(t)
		scope := protocol.NewID()
		for _, p := range []*Mitosis{a, b, c} {
			if err := p.SetScope(scope, []string{a.PeerID(), b.PeerID(), c.PeerID()}); err != nil {
				t.Fatal(err)
			}
		}
		// Hold B's first reply until A has learned a revision from C.
		x, y := net.Pipe()
		gate := make(chan struct{})
		defer func() { _ = x.Close(); _ = y.Close() }()
		server := protocol.NewConn(y, func(ctx context.Context, method string, raw json.RawMessage) (json.RawMessage, error) {
			<-gate
			return b.Handle(ctx, a.PeerID(), method, raw)
		})
		client := protocol.NewConn(x, nil)
		defer func() { _ = server.Close(); _ = client.Close() }()
		a.channels[b.PeerID()] = map[*protocol.Conn]uint64{client: 1}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ps := NewPeers(ctx, a)
		go ps.Reconcile()
		synctest.Wait()
		r, err := c.PublishContact(scope, "third", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.MergeContact(c.PeerID(), r); err != nil {
			t.Fatal(err)
		}
		close(gate)
		synctest.Wait()
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if got, err := b.Versions(a.PeerID(), scope); err != nil || got[c.PeerID()] == "" {
			t.Fatalf("B missed C's revision: %v %v", got, err)
		}
	})
}
