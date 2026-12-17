package filestore

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDiskRoundTrip(t *testing.T) {
	d := NewDisk(t.TempDir())
	ctx := context.Background()

	n, err := d.Put(ctx, "a/b/c.txt", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("wrote %d bytes, want 5", n)
	}

	rc, err := d.Open(ctx, "a/b/c.txt")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(rc)
	rc.Close() // close before delete (Windows holds the handle)
	if buf.String() != "hello" {
		t.Fatalf("read %q, want hello", buf.String())
	}

	if err := d.Delete(ctx, "a/b/c.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(ctx, "a/b/c.txt"); err == nil {
		t.Fatal("expected open after delete to fail")
	}
}

func TestSafeKeyRejectsTraversal(t *testing.T) {
	for _, k := range []string{"..", "../x", "a/../../b", "", ".", "/etc/passwd", `\etc\passwd`, "c:/windows"} {
		if _, err := SafeKey("/root", k); err == nil {
			t.Errorf("SafeKey(%q) should be rejected", k)
		}
	}
	if _, err := SafeKey("/root", "a/b.txt"); err != nil {
		t.Errorf("SafeKey(a/b.txt) should be ok: %v", err)
	}
}
