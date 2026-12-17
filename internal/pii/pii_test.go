package pii

import (
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	c, err := New("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Enabled() {
		t.Fatal("expected enabled cipher")
	}

	pt := "13800138000"
	ct, err := c.Encrypt(pt)
	if err != nil {
		t.Fatal(err)
	}
	if ct == pt {
		t.Fatal("ciphertext must differ from plaintext")
	}
	got, err := c.Decrypt(ct)
	if err != nil {
		t.Fatal(err)
	}
	if got != pt {
		t.Fatalf("round trip = %q, want %q", got, pt)
	}
}

func TestRandomNonce(t *testing.T) {
	c, _ := New("secret-key")
	a, _ := c.Encrypt("x")
	b, _ := c.Encrypt("x")
	if a == b {
		t.Fatal("same plaintext must yield different ciphertext (random nonce)")
	}
}

func TestDisabledPassthrough(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	if c != nil {
		t.Fatal("empty secret should yield a nil (disabled) cipher")
	}
}

func TestTamperDetected(t *testing.T) {
	c, _ := New("secret-key")
	ct, _ := c.Encrypt("data")
	// Flip a character in the ciphertext.
	i := strings.IndexAny(ct, "abcdef")
	tampered := ct[:i] + "X" + ct[i+1:]
	if _, err := c.Decrypt(tampered); err == nil {
		t.Fatal("expected GCM authentication failure on tampered ciphertext")
	}
}

func TestShortCiphertext(t *testing.T) {
	c, _ := New("secret-key")
	if _, err := c.Decrypt("abcd"); err == nil {
		t.Fatal("expected error on short ciphertext")
	}
}
