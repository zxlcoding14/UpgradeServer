// Package store abstracts the persistence layer behind a single interface so
// the service runs unchanged against PostgreSQL (production) or an in-memory
// store (tests and local no-DB smoke).
package store

import (
	"context"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// Store is the persistence contract for the upgrade service.
type Store interface {
	// Ping checks backend reachability (used by /readyz).
	Ping(ctx context.Context) error

	// Releases returns active releases for a product with channel/arch matched
	// exactly or via "*" wildcard (e.g. arch="*" serves any arch).
	Releases(ctx context.Context, product, channel, arch string) ([]upgrade.Release, error)

	// UpsertDevice records or refreshes a device's identity and last-seen
	// version (idempotent by device_id).
	UpsertDevice(ctx context.Context, d upgrade.Device) error

	// InsertEvent appends one funnel event. It returns inserted=false when the
	// event was suppressed as a duplicate (installed events are deduplicated
	// per (device_id, new_version)).
	InsertEvent(ctx context.Context, e upgrade.Event) (inserted bool, err error)

	// Summary returns aggregate counters for the stats endpoint.
	Summary(ctx context.Context) (upgrade.Summary, error)

	// RecentInstalls returns up to limit most-recent "installed" records
	// (newest first).
	RecentInstalls(ctx context.Context, limit int) ([]upgrade.InstallRecord, error)

	Close()
}
