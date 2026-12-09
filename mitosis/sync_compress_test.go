package mitosis

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
)

func TestVaultCompressionV2AndSavings(t *testing.T) {
	newPeer := func() *Mitosis {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return &Mitosis{state: state{Key: priv}}
	}

	alice, bob := newPeer(), newPeer()
	aliceDK, err := alice.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	bobDK, err := bob.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]*mlkem.EncapsulationKey768{
		alice.PeerID(): aliceDK.EncapsulationKey(),
		bob.PeerID():   bobDK.EncapsulationKey(),
	}

	// Realistic 50-file + memory vault payload.
	entries := make(map[string]json.RawMessage, 60)
	versions := make(map[string]version, 60)
	for i := range 50 {
		name := fmt.Sprintf("docs/project-%02d/notes-%02d.md", i%5, i)
		content := fmt.Sprintf("# Project %d Notes\n\n", i) +
			strings.Repeat("The Mitosis sync engine replicates encrypted vaults across paired devices using hybrid X25519+ML-KEM-768 envelopes and AES-256-GCM.\n", 18)
		raw := JSON(map[string]any{
			"path":     name,
			"content":  content,
			"mod_time": 1700000000000 + int64(i*1000),
		})
		entries[name] = raw
		versions[name] = version{V: uint64(i + 1), By: alice.PeerID(), D: digests(raw)}
	}
	for i := range 10 {
		name := fmt.Sprintf("memory/fact-%02d", i)
		raw := JSON(map[string]any{
			"id":      name,
			"summary": strings.Repeat("User prefers pure Go stdlib implementations with zero external dependencies and deterministic builds. ", 6),
			"tags":    []string{"engineering", "preferences", "orb", "mitosis"},
		})
		entries[name] = raw
		versions[name] = version{V: uint64(51 + i), By: alice.PeerID(), D: digests(raw)}
	}
	body := vaultBody{Entries: entries, Versions: versions}

	recips := []string{alice.PeerID(), bob.PeerID()}
	uncompressedBlob, err := sealVault(recips, keys, false, body)
	if err != nil {
		t.Fatalf("uncompressed sealVault: %v", err)
	}
	compressedBlob, err := sealVault(recips, keys, true, body)
	if err != nil {
		t.Fatalf("compressed sealVault: %v", err)
	}

	if binary.BigEndian.Uint16(compressedBlob[:2]) != vaultMagicHybrid || binary.BigEndian.Uint16(compressedBlob[2:4]) != vaultVersionHybrid {
		t.Fatalf("expected v2 hybrid header, got %x", compressedBlob[:6])
	}

	savedPct := 100.0 * float64(len(uncompressedBlob)-len(compressedBlob)) / float64(len(uncompressedBlob))
	t.Logf("50-file + 10-memory v2 PQ vault: uncompressed=%d bytes, compressed=%d bytes, saved=%.2f%%",
		len(uncompressedBlob), len(compressedBlob), savedPct)

	if len(compressedBlob) >= len(uncompressedBlob)/2 {
		t.Fatalf("expected >50%% compression savings on realistic text vault, got %.2f%%", savedPct)
	}

	// Both peers open the compressed v2 vault cleanly and recover exact entries.
	for _, peer := range []*Mitosis{alice, bob} {
		got, gotRecips, err := peer.open(compressedBlob)
		if err != nil {
			t.Fatalf("open compressed v2 vault failed: %v", err)
		}
		if len(gotRecips) != 2 || len(got.Entries) != len(body.Entries) {
			t.Fatalf("unexpected open result: recips=%d entries=%d", len(gotRecips), len(got.Entries))
		}
		for k, want := range body.Entries {
			if !bytes.Equal(got.Entries[k], want) {
				t.Fatalf("entry %q mismatch after round-trip", k)
			}
		}
	}
}

func TestVaultCompressionMixedGroupFallback(t *testing.T) {
	alice, bob, legacy := newMitosis(t), newMitosis(t), newMitosis(t)
	group := groupID(alice.PeerID())

	// Publish contact records: bob advertises "z": true, legacy does NOT advertise "z".
	bob.mu.Lock()
	bob.state.Scopes[group] = []string{alice.PeerID(), bob.PeerID(), legacy.PeerID()}
	bobRec, err := bob.publishContact(group, "bob", nil, false, map[string]json.RawMessage{
		"z": JSON(true),
	})
	bob.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	legacy.mu.Lock()
	legacy.state.Scopes[group] = []string{alice.PeerID(), bob.PeerID(), legacy.PeerID()}
	legacyRec, err := legacy.publishContact(group, "legacy", nil, false, map[string]json.RawMessage{})
	legacy.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	alice.mu.Lock()
	alice.state.Records[group+"/"+bob.PeerID()] = bobRec
	alice.state.Records[group+"/"+legacy.PeerID()] = legacyRec
	allSupport := alice.recipientSupportsCompress(group, []string{bob.PeerID()})
	mixedSupport := alice.recipientSupportsCompress(group, []string{bob.PeerID(), legacy.PeerID()})
	alice.mu.Unlock()

	if !allSupport {
		t.Fatal("expected recipientSupportsCompress=true when all recipients advertise z")
	}
	if mixedSupport {
		t.Fatal("expected recipientSupportsCompress=false when a peer lacks z capability")
	}

	body := vaultBody{
		Entries: map[string]json.RawMessage{
			"doc.md": JSON(strings.Repeat("compressible content ", 50)),
		},
	}
	blob, err := sealVault([]string{bob.PeerID(), legacy.PeerID()}, nil, mixedSupport, body)
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []*Mitosis{bob, legacy} {
		got, _, err := peer.open(blob)
		if err != nil {
			t.Fatalf("peer failed to open mixed-group fallback vault: %v", err)
		}
		if !bytes.Equal(got.Entries["doc.md"], body.Entries["doc.md"]) {
			t.Fatalf("entry mismatch on peer")
		}
	}
}

func TestVaultPipelinedChunkFetch(t *testing.T) {
	ctx := context.Background()
	owner, member := newMitosis(t), newMitosis(t)

	// Link owner and member over an in-memory pipe.
	near, far := net.Pipe()
	served := make(chan error, 1)
	go func() {
		_, _, err := owner.Connect(ctx, far, "", true)
		served <- err
	}()
	if _, _, err := member.Connect(ctx, near, owner.PeerID(), false); err != nil || <-served != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Build a >1.5 MiB incompressible vault (4 chunks at 512 KiB/chunk).
	rawPayload := make([]byte, 1600<<10) // 1.6 MiB
	if _, err := rand.Read(rawPayload); err != nil {
		t.Fatal(err)
	}
	body := vaultBody{
		Entries: map[string]json.RawMessage{
			"large.bin": JSON(rawPayload),
		},
	}
	blob, err := sealVault([]string{member.PeerID()}, nil, false, body)
	if err != nil {
		t.Fatalf("sealVault: %v", err)
	}
	if len(blob) <= 3*vaultChunk {
		t.Fatalf("expected >3 chunks (>1.5 MiB), got %d bytes", len(blob))
	}

	group := groupID(owner.PeerID())
	digest := vaultDigest(blob)
	owner.mu.Lock()
	owner.state.Group = group
	owner.state.Scopes[group] = []string{owner.PeerID(), member.PeerID()}
	owner.vaults[digest] = blob
	owner.mu.Unlock()

	ptr := pointer{Schema: vaultSchema, Digest: digest, Size: len(blob)}
	fetched, err := member.fetch(ctx, ptr, owner.PeerID(), true)
	if err != nil {
		t.Fatalf("pipelined fetch failed: %v", err)
	}
	if !bytes.Equal(fetched, blob) {
		t.Fatalf("fetched bytes mismatch: got %d bytes, want %d bytes", len(fetched), len(blob))
	}
	if vaultDigest(fetched) != digest {
		t.Fatalf("fetched digest mismatch")
	}

	got, _, err := member.open(fetched)
	if err != nil {
		t.Fatalf("member.open failed: %v", err)
	}
	if !bytes.Equal(got.Entries["large.bin"], body.Entries["large.bin"]) {
		t.Fatalf("reconstructed large.bin payload mismatch")
	}
	t.Logf("pipelined vault.get fetched %d bytes (%d chunks) with exact SHA-256 match",
		len(fetched), (len(fetched)+vaultChunk-1)/vaultChunk)
}
