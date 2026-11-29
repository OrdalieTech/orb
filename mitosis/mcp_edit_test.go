package mitosis

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/internal/filelock"
	"github.com/OrdalieTech/orb/plugins/mcp"
)

// A member switching off a server the group shares keeps it off, and the owner takes the change,
// instead of the group's value coming back at the next sync.
func TestSyncMemberSwitchesOffASharedMCPServer(t *testing.T) {
	ctx := t.Context()
	owner, member := newMitosis(t), newMitosis(t)
	files := map[*Mitosis]string{}
	for _, m := range []*Mitosis{owner, member} {
		files[m] = filepath.Join(t.TempDir(), "mcp.json")
		m.SetClass("mcp", mcp.SharedServers{Document: filelock.File{Path: files[m], Perm: 0o600, Atomic: true}})
	}
	if err := os.WriteFile(files[owner], []byte(`{"mcpServers": {"docs": {"url": "https://mcp.example.com/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = owner.SavePeer(member.PeerID(), "tc1")
	_ = member.SavePeer(owner.PeerID(), "tc1")
	near, far := net.Pipe()
	served := make(chan error, 1)
	go func() { _, _, err := member.Connect(ctx, far, "", true); served <- err }()
	if _, _, err := owner.Connect(ctx, near, member.PeerID(), false); err != nil || <-served != nil {
		t.Fatal("link", err)
	}
	if _, err := owner.Admin(ctx, "sync", JSON(map[string]string{"add": member.PeerID()})); err != nil {
		t.Fatal(err)
	}
	if _, err := member.Admin(ctx, "sync", JSON(map[string]string{"join": owner.PeerID()})); err != nil {
		t.Fatal(err)
	}
	group := owner.state.Group
	round := func() {
		for range 3 {
			for _, pair := range [][2]*Mitosis{{owner, member}, {member, owner}} {
				if recs, err := pair[0].Contacts(pair[1].PeerID(), group); err == nil {
					for _, r := range recs {
						_, _ = pair[1].MergeContact(pair[0].PeerID(), r)
					}
				}
			}
			for _, m := range []*Mitosis{member, owner} {
				if _, err := m.Sync(ctx, nil); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	read := func(m *Mitosis) string {
		data, _ := os.ReadFile(files[m])
		return strings.Join(strings.Fields(string(data)), "")
	}
	round()
	if !strings.Contains(read(member), "mcp.example.com") {
		t.Fatalf("member did not take the group's server: %s", read(member))
	}
	if _, err := mcp.SetServerEnabled(files[member], "docs", false); err != nil {
		t.Fatal(err)
	}
	round()
	if m, o := read(member), read(owner); !strings.Contains(m, `"enabled":false`) || !strings.Contains(o, `"enabled":false`) {
		t.Fatalf("member's switch-off did not hold:\nmember %s\nowner  %s", m, o)
	}
}
