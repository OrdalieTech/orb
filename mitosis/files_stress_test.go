package mitosis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/files"
	"github.com/OrdalieTech/orb/plugins/files/dirstore"
)

func connectPair(t *testing.T, ctx context.Context, a, b *Mitosis) {
	t.Helper()
	_ = a.SavePeer(b.PeerID(), "tc1")
	_ = b.SavePeer(a.PeerID(), "tc1")
	near, far := net.Pipe()
	served := make(chan error, 1)
	go func() { _, _, err := b.Connect(ctx, far, "", true); served <- err }()
	if _, _, err := a.Connect(ctx, near, b.PeerID(), false); err != nil || <-served != nil {
		t.Fatalf("connect pair: %v", err)
	}
}

func syncMesh(t *testing.T, ctx context.Context, group string, peers []*Mitosis) {
	t.Helper()
	for range 6 {
		for _, src := range peers {
			for _, dst := range peers {
				if src == dst {
					continue
				}
				if recs, err := src.Contacts(dst.PeerID(), group); err == nil {
					for _, r := range recs {
						_, _ = dst.MergeContact(src.PeerID(), r)
					}
				}
			}
		}
		for _, m := range peers {
			if _, err := m.Sync(ctx, nil); err != nil {
				t.Fatalf("sync %s: %v", m.PeerID(), err)
			}
		}
	}
}

func snapshotPack(t *testing.T, ctx context.Context, p *files.Pack) map[string][]byte {
	t.Helper()
	list, err := p.ListFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]byte, len(list))
	for _, e := range list {
		out[e.Path] = append([]byte(nil), e.Data...)
	}
	return out
}

func assertConverged(t *testing.T, ctx context.Context, packs []*files.Pack) map[string][]byte {
	t.Helper()
	ref := snapshotPack(t, ctx, packs[0])
	for i := 1; i < len(packs); i++ {
		got := snapshotPack(t, ctx, packs[i])
		if len(got) != len(ref) {
			t.Fatalf("peer %d file count = %d, want %d\npeer0=%v\npeer%d=%v", i, len(got), len(ref), sortedKeys(ref), i, sortedKeys(got))
		}
		for k, v := range ref {
			if !bytes.Equal(got[k], v) {
				t.Fatalf("peer %d diverged on %q: got %q, want %q", i, k, got[k], v)
			}
		}
	}
	return ref
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// End-to-end 3-peer Mitosis stress test: Owner (native DirStore) + Member A (native DirStore)
// + Member B (portable DocumentStore, simulating a browser tab). Verifies sequential edits,
// direct on-disk agent writes, member edits, concurrent offline conflicts, deletions,
// randomized multi-round workloads, full convergence, and zero idle writes.
func TestFilesPackThreePeerMeshStressAndConvergence(t *testing.T) {
	ctx := t.Context()
	owner, memA, memB := newMitosis(t), newMitosis(t), newMitosis(t)

	ownerDir := filepath.Join(t.TempDir(), "shared")
	memADir := filepath.Join(t.TempDir(), "shared")
	ownerStore, err := dirstore.Open(ownerDir)
	if err != nil {
		t.Fatal(err)
	}
	memAStore, err := dirstore.Open(memADir)
	if err != nil {
		t.Fatal(err)
	}
	memBStore := files.NewDocumentStore(&document.Memory{})

	cfg := files.Config{MaxBytes: 4 << 20, MaxFileBytes: 512 << 10, MaxFiles: 256}
	pOwner := files.New(ownerStore, cfg)
	pA := files.New(memAStore, cfg)
	pB := files.New(memBStore, cfg)
	owner.SetClass("files", pOwner)
	memA.SetClass("files", pA)
	memB.SetClass("files", pB)

	connectPair(t, ctx, owner, memA)
	connectPair(t, ctx, owner, memB)
	if _, err := owner.Admin(ctx, "sync", JSON(map[string]string{"add": memA.PeerID()})); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Admin(ctx, "sync", JSON(map[string]string{"add": memB.PeerID()})); err != nil {
		t.Fatal(err)
	}
	if _, err := memA.Admin(ctx, "sync", JSON(map[string]string{"join": owner.PeerID()})); err != nil {
		t.Fatal(err)
	}
	if _, err := memB.Admin(ctx, "sync", JSON(map[string]string{"join": owner.PeerID()})); err != nil {
		t.Fatal(err)
	}

	group := owner.state.Group
	peers := []*Mitosis{memA, memB, owner}
	packs := []*files.Pack{pOwner, pA, pB}
	ts := time.Now().UnixMilli()

	// 1. Direct plain-file write on disk by an agent (no Orb SDK knowledge needed).
	if err := os.MkdirAll(filepath.Join(ownerDir, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ownerDir, "notes", "todo.md"), []byte("v1 from agent"), 0o600); err != nil {
		t.Fatal(err)
	}
	syncMesh(t, ctx, group, peers)
	snap := assertConverged(t, ctx, packs)
	if string(snap["notes/todo.md"]) != "v1 from agent" || len(snap) != 1 {
		t.Fatalf("after initial sync: %v", snap)
	}

	// 2. Normal sequential edit by Owner -> must NOT create any .conflict- file.
	if _, err := pOwner.WriteFile(ctx, "notes/todo.md", []byte("v2 from owner"), ts+10); err != nil {
		t.Fatal(err)
	}
	syncMesh(t, ctx, group, peers)
	snap = assertConverged(t, ctx, packs)
	if string(snap["notes/todo.md"]) != "v2 from owner" || len(snap) != 1 {
		t.Fatalf("normal owner edit created extra/wrong files: %v", sortedKeys(snap))
	}

	// 3. Normal sequential edit by Member A (non-owner) -> must propagate to Owner & Member B with zero conflicts.
	if _, err := pA.WriteFile(ctx, "notes/todo.md", []byte("v3 from memberA"), ts+20); err != nil {
		t.Fatal(err)
	}
	syncMesh(t, ctx, group, peers)
	snap = assertConverged(t, ctx, packs)
	if string(snap["notes/todo.md"]) != "v3 from memberA" || len(snap) != 1 {
		t.Fatalf("normal member edit failed or spawned conflict: %q keys=%v", snap["notes/todo.md"], sortedKeys(snap))
	}

	// 4. True concurrent offline edit: Owner & Member B both edit notes/todo.md before syncing.
	if _, err := pOwner.WriteFile(ctx, "notes/todo.md", []byte("v4 owner branch"), ts+30); err != nil {
		t.Fatal(err)
	}
	if _, err := pB.WriteFile(ctx, "notes/todo.md", []byte("v4 browser branch"), ts+31); err != nil {
		t.Fatal(err)
	}
	syncMesh(t, ctx, group, peers)
	snap = assertConverged(t, ctx, packs)
	if string(snap["notes/todo.md"]) != "v4 owner branch" {
		t.Fatalf("owner version lost: %q", snap["notes/todo.md"])
	}
	foundConflict := false
	for k, v := range snap {
		if strings.HasPrefix(k, "notes/todo.conflict-") && string(v) == "v4 browser branch" {
			foundConflict = true
		}
	}
	if !foundConflict {
		t.Fatalf("concurrent offline edit was lost; keys=%v", sortedKeys(snap))
	}

	// 5. Explicit delete by Member A propagates cleanly to all 3 peers.
	if err := pA.DeleteFile(ctx, "notes/todo.md"); err != nil {
		t.Fatal(err)
	}
	syncMesh(t, ctx, group, peers)
	snap = assertConverged(t, ctx, packs)
	if _, exists := snap["notes/todo.md"]; exists {
		t.Fatal("deleted file survived on mesh")
	}

	// 6. Randomized 20-round multi-peer stress workload (text, UTF-8, binary, nested dirs, edits, deletes).
	rng := rand.New(rand.NewPCG(42, 99))
	paths := make([]string, 30)
	for i := range paths {
		switch i % 4 {
		case 0:
			paths[i] = fmt.Sprintf("notes/doc-%02d.md", i)
		case 1:
			paths[i] = fmt.Sprintf("skills/skill-%02d/SKILL.md", i)
		case 2:
			paths[i] = fmt.Sprintf("configs/cfg-%02d.json", i)
		default:
			paths[i] = fmt.Sprintf("assets/bin-%02d.bin", i)
		}
	}
	for round := range 20 {
		for pi, p := range packs {
			ops := 1 + rng.IntN(4)
			for range ops {
				target := paths[rng.IntN(len(paths))]
				switch rng.IntN(5) {
				case 0: // delete
					_ = p.DeleteFile(ctx, target)
				default: // create or edit
					var payload []byte
					if strings.HasSuffix(target, ".bin") {
						payload = make([]byte, 64+rng.IntN(512))
						for j := range payload {
							payload[j] = byte(rng.IntN(256))
						}
						payload[0] = 0 // force binary
					} else {
						payload = []byte(fmt.Sprintf("# Round %d peer %d\nÉté 🚀 %d\n", round, pi, rng.IntN(100000)))
					}
					if _, err := p.WriteFile(ctx, target, payload, ts+int64(round*100+pi)); err != nil {
						t.Fatalf("round %d peer %d write %s: %v", round, pi, target, err)
					}
				}
			}
		}
		syncMesh(t, ctx, group, peers)
		snap = assertConverged(t, ctx, packs)
		// Verify no recursive .conflict-.conflict- explosion ever occurred.
		for k := range snap {
			if strings.Count(k, ".conflict-") > 1 {
				t.Fatalf("recursive conflict file created: %q", k)
			}
		}
	}

	// 7. Zero idle writes / zero changes once converged.
	for _, m := range peers {
		raw, err := m.Sync(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var res struct {
			Received map[string][]string `json:"received"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Received["files"]) > 0 {
			t.Fatalf("unexpected changes on idle sync round for %s: %v", m.PeerID(), res.Received["files"])
		}
	}
}
