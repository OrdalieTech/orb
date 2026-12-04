package mitosis

import (
	"crypto/ed25519"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"testing"
)

func TestHybridMLKEM768SealOpenAndFallback(t *testing.T) {
	newPeer := func() *Mitosis {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return &Mitosis{state: state{Key: priv}}
	}

	alice := newPeer()
	bob := newPeer()
	charlie := newPeer()

	aliceDK, err := alice.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	bobDK, err := bob.mlkemKey()
	if err != nil {
		t.Fatal(err)
	}
	// Deterministic derivation: calling mlkemKey twice yields identical encapsulation key.
	aliceDK2, err := alice.mlkemKey()
	if err != nil || string(aliceDK.EncapsulationKey().Bytes()) != string(aliceDK2.EncapsulationKey().Bytes()) {
		t.Fatalf("mlkemKey must be deterministic from Ed25519 seed")
	}

	body := vaultBody{
		Entries: map[string]json.RawMessage{
			"note.md": JSON("post-quantum hybrid sealed"),
		},
	}

	// 1. All recipients advertise ML-KEM-768 -> hybrid v2 vault (magic 0xFFFF, version 2).
	keys := map[string]*mlkem.EncapsulationKey768{
		alice.PeerID(): aliceDK.EncapsulationKey(),
		bob.PeerID():   bobDK.EncapsulationKey(),
	}
	hybridBlob, err := seal([]string{alice.PeerID(), bob.PeerID()}, keys, body)
	if err != nil {
		t.Fatalf("hybrid seal failed: %v", err)
	}
	if binary.BigEndian.Uint16(hybridBlob[:2]) != vaultMagicHybrid || binary.BigEndian.Uint16(hybridBlob[2:4]) != vaultVersionHybrid {
		t.Fatalf("expected hybrid v2 header, got %x", hybridBlob[:6])
	}

	gotBob, recips, err := bob.open(hybridBlob)
	if err != nil {
		t.Fatalf("bob failed to open hybrid vault: %v", err)
	}
	if string(gotBob.Entries["note.md"]) != string(body.Entries["note.md"]) || len(recips) != 2 {
		t.Fatalf("bob opened unexpected body=%+v recips=%v", gotBob, recips)
	}

	// Non-recipient fails with unauthorized.
	if _, _, err := charlie.open(hybridBlob); err == nil {
		t.Fatal("charlie unexpectedly opened hybrid vault")
	}

	// Tampering with the ML-KEM-768 ciphertext must fail AEAD verification.
	tampered := append([]byte(nil), hybridBlob...)
	tampered[6+32+32+10] ^= 0xff
	if _, _, err := alice.open(tampered); err == nil {
		t.Fatal("tampered ML-KEM ciphertext unexpectedly decrypted")
	}

	// 2. Mixed-version group (charlie lacks an ML-KEM key) -> transparent v1 fallback.
	v1Blob, err := seal([]string{alice.PeerID(), charlie.PeerID()}, keys, body)
	if err != nil {
		t.Fatalf("v1 fallback seal failed: %v", err)
	}
	if binary.BigEndian.Uint16(v1Blob[:2]) == vaultMagicHybrid {
		t.Fatal("expected v1 fallback when a recipient lacks an ML-KEM-768 key")
	}
	gotCharlie, _, err := charlie.open(v1Blob)
	if err != nil || string(gotCharlie.Entries["note.md"]) != string(body.Entries["note.md"]) {
		t.Fatalf("charlie failed to open v1 fallback vault: %+v %v", gotCharlie, err)
	}
}
