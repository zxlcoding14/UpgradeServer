// Package store abstracts the persistence layer behind a single interface so
// the service runs unchanged against PostgreSQL (production) or an in-memory
// store (tests and local no-DB smoke).
package store

import (
	"context"
	"errors"

	"github.com/zxlcoding14/upgradeserver/internal/feedback"
	"github.com/zxlcoding14/upgradeserver/internal/telemetry"
	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// ErrNotFound is returned by feedback lookups/updates when no row matches.
var ErrNotFound = errors.New("store: not found")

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

	// ---- telemetry -------------------------------------------------------

	// InsertTrackEvents appends a batch of analytics events.
	InsertTrackEvents(ctx context.Context, evs []telemetry.Event) error

	// TrackSummary returns aggregate counters for the track endpoint.
	TrackSummary(ctx context.Context) (telemetry.Summary, error)

	// RecentTrackEvents returns up to limit most-recent track events
	// (newest first).
	RecentTrackEvents(ctx context.Context, limit int) ([]telemetry.Record, error)

	// ---- feedback --------------------------------------------------------

	// InsertFeedback stores one report and returns its new id.
	InsertFeedback(ctx context.Context, f feedback.Feedback) (int64, error)

	// AddFeedbackAttachment links an attachment's metadata to a report.
	AddFeedbackAttachment(ctx context.Context, a feedback.Attachment) error

	// ListFeedback returns one page of reports (descending created_at/id).
	ListFeedback(ctx context.Context, q feedback.ListQuery) (feedback.ListResult, error)

	// GetFeedback returns one report with its attachments (empty if missing).
	GetFeedback(ctx context.Context, id int64) (feedback.Feedback, error)

	// UpdateFeedbackStatus sets a report's status.
	UpdateFeedbackStatus(ctx context.Context, id int64, status feedback.Status) error

	Close()
}
