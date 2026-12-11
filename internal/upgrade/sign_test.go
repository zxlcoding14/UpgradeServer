package upgrade

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"testing"
)

func testPEM(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestSignHexRoundtrip(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSigner(testPEM(t, key), "k1")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"version":"2.0.0.0","strategy":"force"}`)
	sigHex, err := s.SignHex(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(sigHex) != 128 {
		t.Fatalf("sig hex length = %d, want 128 (r||s, 32+32 bytes)", len(sigHex))
	}

	raw, _ := hex.DecodeString(sigHex)
	r := new(big.Int).SetBytes(raw[:32])
	ss := new(big.Int).SetBytes(raw[32:])
	digest := sha256.Sum256(body)
	if !ecdsa.Verify(&key.PublicKey, digest[:], r, ss) {
		t.Error("signature failed to verify against its own public key")
	}
}

func TestSignerRejectsNonP256(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if _, err := NewSigner(pemBytes, "k"); err == nil {
		t.Error("expected error for non-P256 key")
	}
}

func TestPublicHexIs64HexEach(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	x, y := PublicHex(&key.PublicKey)
	if len(x) != 64 || len(y) != 64 {
		t.Fatalf("public coordinates must each be 32 bytes hex, got x=%d y=%d", len(x), len(y))
	}
}
