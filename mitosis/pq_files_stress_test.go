package mitosis

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/files"
	"github.com/OrdalieTech/orb/plugins/files/dirstore"
)

// TestStressHighVolumeFileSyncAndPQVault exercises 220+ files with concurrent edits/merges
// across 3 isolated peers, verifies zero corruption and convergence, and stresses the
// X25519 + ML-KEM-768 v2 hybrid vault upgrade + v1 fallback path.
func TestStressHighVolumeFileSyncAndPQVault(t *testing.T) {
	numFiles := 220
	concurrentEdits := 60
	if testing.Short() || goruntime.GOARCH == "wasm" {
		numFiles = 30
		concurrentEdits = 10
	}

	goruntime.GC()
	var memBefore goruntime.MemStats
	goruntime.ReadMemStats(&memBefore)
	goroutinesBefore := goruntime.NumGoroutine()
	startTotal := time.Now()

	ctx := t.Context()
	scratchRoot, err := os.MkdirTemp("", "orb-stress-mitosis-pq-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratchRoot) })

	owner, memA, memB := newMitosis(t), newMitosis(t), newMitosis(t)

	ownerStore, err := dirstore.Open(filepath.Join(scratchRoot, "owner"))
	if err != nil {
		t.Fatal(err)
	}
	memAStore, err := dirstore.Open(filepath.Join(scratchRoot, "memA"))
	if err != nil {
		t.Fatal(err)
	}
	memBStore := files.NewDocumentStore(&document.Memory{})

	cfg := files.Config{MaxBytes: 16 << 20, MaxFileBytes: 512 << 10, MaxFiles: 512}
	pOwner := files.New(ownerStore, cfg)
	pA := files.New(memAStore, cfg)
	pB := files.New(memBStore, cfg)
	owner.SetClass("files", pOwner)
	memA.SetClass("files", pA)
	memB.SetClass("files", pB)

	// Connect mesh and form sync group.
	connectPair(t, ctx, owner, memA)
	connectPair(t, ctx, owner, memB)
	connectPair(t, ctx, memA, memB)

	if _, err := owner.Admin(ctx, "sync", JSON(map[string]string{"add": memA.PeerID()})); err != nil {
		t.Fatalf("add memA: %v", err)
	}
	if _, err := owner.Admin(ctx, "sync", JSON(map[string]string{"add": memB.PeerID()})); err != nil {
		t.Fatalf("add memB: %v", err)
	}
	if _, err := memA.Admin(ctx, "sync", JSON(map[string]string{"join": owner.PeerID()})); err != nil {
		t.Fatalf("memA join: %v", err)
	}
	if _, err := memB.Admin(ctx, "sync", JSON(map[string]string{"join": owner.PeerID()})); err != nil {
		t.Fatalf("memB join: %v", err)
	}
	group := owner.state.Group

	peers := []*Mitosis{memA, memB, owner}
	packs := []*files.Pack{pOwner, pA, pB}

	// Phase 1: Bulk create 220+ files across the 3 peers concurrently.
	bulkStart := time.Now()
	ts := time.Now().UnixMilli()
	var wg sync.WaitGroup
	for i := range numFiles {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pack := packs[idx%len(packs)]
			rel := fmt.Sprintf("dir-%02d/file-%04d.txt", idx%16, idx)
			payload := fmt.Sprintf("initial-content-%04d-%s", idx, bytes.Repeat([]byte("x"), 256))
			if _, err := pack.WriteFile(ctx, rel, []byte(payload), ts+int64(idx)); err != nil {
				t.Errorf("write %s: %v", rel, err)
			}
		}(i)
	}
	wg.Wait()

	// Converge across the 3-peer mesh.
	convStart := time.Now()
	syncMesh(t, ctx, group, peers)
	bulkConvLatency := time.Since(convStart)

	snap1 := assertConverged(t, ctx, packs)
	if len(snap1) != numFiles {
		t.Fatalf("expected %d converged files, got %d", numFiles, len(snap1))
	}

	// Phase 2: Concurrent edits & deletions across the 3 peers (one worker per peer), then re-converge.
	editStart := time.Now()
	ts2 := ts + 10_000
	for pIdx, pack := range packs {
		wg.Add(1)
		go func(peerIdx int, pk *files.Pack) {
			defer wg.Done()
			for idx := range concurrentEdits {
				if (idx+1)%len(packs) != peerIdx {
					continue
				}
				rel := fmt.Sprintf("dir-%02d/file-%04d.txt", idx%16, idx)
				if idx%5 == 0 {
					if err := pk.DeleteFile(ctx, rel); err != nil {
						t.Errorf("delete %s on pack %d: %v", rel, peerIdx, err)
					}
				} else {
					if _, err := pk.WriteFile(ctx, rel, []byte(fmt.Sprintf("updated-v2-%04d", idx)), ts2+int64(idx)); err != nil {
						t.Errorf("update %s on pack %d: %v", rel, peerIdx, err)
					}
				}
			}
		}(pIdx, pack)
	}
	wg.Wait()
	syncMesh(t, ctx, group, peers)
	editConvLatency := time.Since(editStart)

	snap2 := assertConverged(t, ctx, packs)
	// Verify zero corruption on non-deleted updated files.
	for i := range concurrentEdits {
		rel := fmt.Sprintf("dir-%02d/file-%04d.txt", i%16, i)
		if i%5 == 0 {
			if _, ok := snap2[rel]; ok {
				t.Fatalf("expected %s to be deleted after convergence", rel)
			}
		} else {
			want := fmt.Sprintf("updated-v2-%04d", i)
			if string(snap2[rel]) != want {
				t.Fatalf("corrupted file %s: got %q, want %q", rel, snap2[rel], want)
			}
		}
	}

	// Phase 3: PQ Hybrid Vault (X25519 + ML-KEM-768) v2 upgrade & v1 fallback under load.
	pqStart := time.Now()
	ownerDK, err := owner.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	memADK, err := memA.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	memBDK, err := memB.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	_, legacyPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	legacy := &Mitosis{state: state{Key: legacyPriv}}

	allKeys := map[string]*mlkem.EncapsulationKey768{
		owner.PeerID(): ownerDK.EncapsulationKey(),
		memA.PeerID():  memADK.EncapsulationKey(),
		memB.PeerID():  memBDK.EncapsulationKey(),
	}
	recipsV2 := []string{owner.PeerID(), memA.PeerID(), memB.PeerID()}
	recipsMixed := []string{owner.PeerID(), memA.PeerID(), legacy.PeerID()}

	pqRounds := 50
	if testing.Short() || goruntime.GOARCH == "wasm" {
		pqRounds = 10
	}
	for r := range pqRounds {
		body := vaultBody{
			Entries: map[string]json.RawMessage{
				fmt.Sprintf("entry-%d", r): JSON(fmt.Sprintf("payload-%d", r)),
			},
		}
		// 1. All PQ-capable -> hybrid v2 vault.
		blobV2, err := seal(recipsV2, allKeys, body)
		if err != nil {
			t.Fatalf("round %d v2 seal: %v", r, err)
		}
		if binary.BigEndian.Uint16(blobV2[:2]) != vaultMagicHybrid || binary.BigEndian.Uint16(blobV2[2:4]) != vaultVersionHybrid {
			t.Fatalf("round %d expected v2 hybrid header, got %x", r, blobV2[:4])
		}
		for _, p := range peers {
			got, _, err := p.open(blobV2)
			if err != nil {
				t.Fatalf("round %d peer %s open v2: %v", r, p.PeerID(), err)
			}
			if string(got.Entries[fmt.Sprintf("entry-%d", r)]) != string(body.Entries[fmt.Sprintf("entry-%d", r)]) {
				t.Fatalf("round %d v2 payload mismatch", r)
			}
		}

		// 2. Mixed group with legacy peer -> transparent v1 fallback.
		blobV1, err := seal(recipsMixed, allKeys, body)
		if err != nil {
			t.Fatalf("round %d v1 fallback seal: %v", r, err)
		}
		if binary.BigEndian.Uint16(blobV1[:2]) == vaultMagicHybrid {
			t.Fatalf("round %d expected v1 fallback header", r)
		}
		gotLegacy, _, err := legacy.open(blobV1)
		if err != nil || string(gotLegacy.Entries[fmt.Sprintf("entry-%d", r)]) != string(body.Entries[fmt.Sprintf("entry-%d", r)]) {
			t.Fatalf("round %d legacy open v1 failed: %v", r, err)
		}
	}
	pqElapsed := time.Since(pqStart)

	// Close peers and measure goroutines & allocs.
	for _, p := range peers {
		_ = p.Close()
	}
	time.Sleep(100 * time.Millisecond)
	goruntime.GC()
	var memAfter goruntime.MemStats
	goruntime.ReadMemStats(&memAfter)
	goroutinesAfter := goruntime.NumGoroutine()

	totalElapsed := time.Since(startTotal)
	t.Logf("PQ+Files stress (%d files, %d edits, %d PQ rounds): bulkConv=%v (%.0f files/s), editConv=%v, pqTime=%v, total=%v, goroutines=%d->%d (delta=%+d), totalAlloc=%.2fMB",
		numFiles, concurrentEdits, pqRounds,
		bulkConvLatency, float64(numFiles)/time.Since(bulkStart).Seconds(),
		editConvLatency, pqElapsed, totalElapsed,
		goroutinesBefore, goroutinesAfter, goroutinesAfter-goroutinesBefore,
		float64(memAfter.TotalAlloc-memBefore.TotalAlloc)/(1024*1024))
}
