package mitosis

import (
	"net"
	"slices"
	"strings"
	"testing"

	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/internal/document"
)

func openTearMesh(t *testing.T, n int) ([]*Mitosis, []*document.Memory, func(peers ...*Mitosis)) {
	t.Helper()
	ctx := t.Context()
	peers := make([]*Mitosis, n)
	docs := make([]*document.Memory, n)
	for i := range n {
		m := newMitosis(t)
		d := &document.Memory{}
		m.SetClass("credentials", aiauth.NewDocumentStore(d))
		peers[i] = m
		docs[i] = d
	}
	for i := range n {
		for j := i + 1; j < n; j++ {
			near, far := net.Pipe()
			t.Cleanup(func() { _ = near.Close(); _ = far.Close() })
			served := make(chan error, 1)
			go func(y *Mitosis, conn net.Conn) {
				_, _, err := y.Connect(ctx, conn, "", true)
				served <- err
			}(peers[j], far)
			if _, _, err := peers[i].Connect(ctx, near, peers[j].PeerID(), false); err != nil || <-served != nil {
				t.Fatalf("link %d<->%d: %v", i, j, err)
			}
			peers[i].mu.Lock()
			peers[i].state.Peers[peers[j].PeerID()] = "mem://" + peers[j].PeerID()
			peers[i].mu.Unlock()
			peers[j].mu.Lock()
			peers[j].state.Peers[peers[i].PeerID()] = "mem://" + peers[i].PeerID()
			peers[j].mu.Unlock()
		}
	}
	round := func(list ...*Mitosis) {
		if len(list) == 0 {
			list = peers
		}
		for range 3 {
			for _, p := range list {
				_, _ = p.SyncAdmin(ctx, JSON(struct{}{}), nil)
				for _, from := range list {
					from.mu.Lock()
					g := from.state.Group
					from.mu.Unlock()
					if g == "" {
						continue
					}
					for _, to := range list {
						if from == to {
							continue
						}
						records, _ := from.Contacts(to.PeerID(), g)
						for _, r := range records {
							_, _ = to.MergeContact(from.PeerID(), r)
						}
					}
				}
			}
		}
	}
	return peers, docs, round
}

// Regression: a demoted owner's un-replicated local writes must be handed in to remaining owners
// instead of being skipped by stale owner-stamped b.state.Versions.
func TestSyncDemotedOwnerUnreplicatedWriteConverges(t *testing.T) {
	ctx := t.Context()
	peers, docs, round := openTearMesh(t, 2)
	p0, p1 := peers[0], peers[1]

	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"add": p1.PeerID()}), nil); err != nil {
		t.Fatalf("add p1: %v", err)
	}
	if _, err := p1.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil); err != nil {
		t.Fatalf("join p0: %v", err)
	}
	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"promote": p1.PeerID()}), nil); err != nil {
		t.Fatalf("promote p1: %v", err)
	}
	round()

	_ = document.Replace(ctx, docs[1], []byte(`{"openai":{"type":"api_key","key":"sk-demoted-write"}}`))
	if _, err := p1.SyncAdmin(ctx, JSON(struct{}{}), nil); err != nil {
		t.Fatalf("p1 sync: %v", err)
	}
	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"demote": p1.PeerID()}), nil); err != nil {
		t.Fatalf("demote p1: %v", err)
	}
	round()

	raw0, _ := docs[0].Read(ctx)
	raw1, _ := docs[1].Read(ctx)
	if !strings.Contains(string(raw0), "sk-demoted-write") || !strings.Contains(string(raw1), "sk-demoted-write") {
		t.Fatalf("demoted owner write diverged: p0=%s p1=%s", raw0, raw1)
	}
}

// Regression: partitioned dual-owner concurrent demote where one owner advances further (v5 -> v6)
// must converge instead of split-braining when the sibling's v5 record was overwritten by v6.
func TestSyncDualOwnerPartitionedAdvanceConverges(t *testing.T) {
	ctx := t.Context()
	peers, _, round := openTearMesh(t, 3)
	p0, p1, p2 := peers[0], peers[1], peers[2]

	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p1.PeerID()}), nil)
	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p2.PeerID()}), nil)
	_, _ = p1.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	_, _ = p2.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"promote": p1.PeerID()}), nil)
	round()

	// Partitioned concurrent changes (no contact exchange between p0 and p1 until both finish):
	// p0 demotes p1 (v4) and promotes p2 (v5); p1 concurrently demotes p0 (v4).
	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"demote": p1.PeerID()}), nil); err != nil {
		t.Fatalf("p0 demote p1: %v", err)
	}
	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"promote": p2.PeerID()}), nil); err != nil {
		t.Fatalf("p0 promote p2: %v", err)
	}
	if _, err := p1.SyncAdmin(ctx, JSON(map[string]string{"demote": p0.PeerID()}), nil); err != nil {
		t.Fatalf("p1 demote p0: %v", err)
	}
	// Reconnect and exchange contacts across the group; p1 must adopt p0's longer v5 branch.
	round()

	p0.mu.Lock()
	wantVer := p0.state.GroupVersion
	wantOwners := slices.Clone(p0.state.Owners)
	p0.mu.Unlock()

	p1.mu.Lock()
	gotVer := p1.state.GroupVersion
	gotOwners := slices.Clone(p1.state.Owners)
	p1.mu.Unlock()

	if gotVer != wantVer || !slices.Equal(gotOwners, wantOwners) {
		t.Fatalf("split-brain: p1=(v%d, %v) want p0=(v%d, %v)", gotVer, gotOwners, wantVer, wantOwners)
	}
}

// Regression: leaving a group and later founding a new group must allocate a distinct group ID
// via GroupEpoch so the new group never collides with the previous group still active on other peers.
func TestSyncLeaveAndRefoundUsesDistinctGroupID(t *testing.T) {
	ctx := t.Context()
	peers, _, round := openTearMesh(t, 3)
	p0, p1, p2 := peers[0], peers[1], peers[2]

	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p1.PeerID()}), nil)
	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p2.PeerID()}), nil)
	_, _ = p1.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	_, _ = p2.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"promote": p1.PeerID()}), nil)
	round()

	p0.mu.Lock()
	firstGroup := p0.state.Group
	p0.mu.Unlock()

	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"remove": p0.PeerID()}), nil); err != nil {
		t.Fatalf("p0 leave: %v", err)
	}
	round(p1, p2)

	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"add": p2.PeerID()}), nil); err != nil {
		t.Fatalf("p0 refound: %v", err)
	}
	p0.mu.Lock()
	secondGroup := p0.state.Group
	p0.mu.Unlock()
	if secondGroup == "" || secondGroup == firstGroup {
		t.Fatalf("refounded group collided with prior group ID %q", firstGroup)
	}
}

// Regression: joining a peer that is already in the caller's own sync group must be a no-op
// rather than calling b.leave() and wiping GroupVersion, Scopes, and Records.
func TestSyncJoinSameGroupDoesNotResetOwnerState(t *testing.T) {
	ctx := t.Context()
	peers, _, round := openTearMesh(t, 3)
	p0, p1, p2 := peers[0], peers[1], peers[2]

	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p1.PeerID()}), nil)
	_, _ = p0.SyncAdmin(ctx, JSON(map[string]string{"add": p2.PeerID()}), nil)
	_, _ = p1.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	_, _ = p2.SyncAdmin(ctx, JSON(map[string]string{"join": p0.PeerID()}), nil)
	round()

	p0.mu.Lock()
	verBefore := p0.state.GroupVersion
	membersBefore := slices.Clone(p0.state.Scopes[p0.state.Group])
	p0.mu.Unlock()

	if _, err := p0.SyncAdmin(ctx, JSON(map[string]string{"join": p1.PeerID()}), nil); err != nil {
		t.Fatalf("join same-group peer: %v", err)
	}
	p0.mu.Lock()
	verAfter := p0.state.GroupVersion
	membersAfter := slices.Clone(p0.state.Scopes[p0.state.Group])
	p0.mu.Unlock()

	if verAfter < verBefore || !slices.Equal(membersAfter, membersBefore) {
		t.Fatalf("same-group join corrupted state: before=(v%d, %v) after=(v%d, %v)", verBefore, membersBefore, verAfter, membersAfter)
	}
}
