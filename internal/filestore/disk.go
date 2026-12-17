package filestore

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Disk stores blobs under a directory on the local filesystem. Keys must be
// sanitized by the caller (see SafeKey). It is the default backend for single
// -instance and local smoke deployments; multi-replica production should use a
// shared object store behind the same Store interface.
type Disk struct {
	root string
}

// NewDisk returns a Disk rooted at dir. The directory is created on first use.
func NewDisk(dir string) *Disk { return &Disk{root: dir} }

// Root returns the configured base directory.
func (d *Disk) Root() string { return d.root }

// SafeKey maps a key into a safe relative path inside root, rejecting traversal
// attempts. Keys may be nested ("feedback/2026-12/x.png"); they must not escape
// root. Handles both slash separators and Windows rooted paths (which are not
// caught by filepath.IsAbs when they lack a drive letter).
func SafeKey(root, key string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(key))
	if clean == "." || clean == "" ||
		filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" ||
		clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) ||
		strings.HasPrefix(clean, string(filepath.Separator)) {
		return "", errors.New("filestore: unsafe key")
	}
	return filepath.Join(root, clean), nil
}

func (d *Disk) Put(_ context.Context, key string, r io.Reader) (int64, error) {
	p, err := SafeKey(d.root, key)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return n, err
}

func (d *Disk) Open(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := SafeKey(d.root, key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (d *Disk) Delete(_ context.Context, key string) error {
	p, err := SafeKey(d.root, key)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
