// Package filestore abstracts where feedback attachment bytes are kept. The
// service streams uploads into a Store and later streams them back for the
// admin download endpoint; only metadata (storage key, size, sha256) reaches
// the database. A single disk-backed implementation keeps the default build
// stdlib-only and offline-testable; other backends can be added behind the same
// interface without touching httpapi.
package filestore

import (
	"context"
	"io"
)

// Store persists and retrieves opaque blobs keyed by a server-generated key.
type Store interface {
	// Put writes r under key and returns the number of bytes written.
	Put(ctx context.Context, key string, r io.Reader) (int64, error)
	// Open returns a reader for key; the caller must Close it.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes key (best-effort).
	Delete(ctx context.Context, key string) error
}
