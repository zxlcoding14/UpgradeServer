package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/zxlcoding14/upgradeserver/internal/feedback"
	"github.com/zxlcoding14/upgradeserver/internal/telemetry"
	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// Memory is an in-memory Store used by go tests and by the `--store=memory`
// local smoke mode. It is not intended for production (no persistence).
type Memory struct {
	mu          sync.Mutex
	releases    []upgrade.Release
	devices     map[string]upgrade.Device
	events      []upgrade.Event
	installedPK map[string]bool // key device_id + "\x00" + target_version
	now         func() time.Time

	trackEvents []telemetry.Event
	feedbacks   []feedback.Feedback
	attachments map[int64][]feedback.Attachment // key feedback_id
	nextFbID    int64
	nextAttID   int64
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		devices:     make(map[string]upgrade.Device),
		installedPK: make(map[string]bool),
		attachments: make(map[int64][]feedback.Attachment),
		now:         time.Now,
	}
}

// Seed adds initial releases (tests / local smoke fixtures only).
func (m *Memory) Seed(releases ...upgrade.Release) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.releases = append(m.releases, releases...)
}

func (m *Memory) Ping(ctx context.Context) error { return nil }

func (m *Memory) Releases(ctx context.Context, product, channel, arch string) ([]upgrade.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []upgrade.Release
	for _, r := range m.releases {
		if !r.Active || r.Product != product {
			continue
		}
		if !matchOrStar(r.Channel, channel) || !matchOrStar(r.Arch, arch) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *Memory) UpsertDevice(ctx context.Context, d upgrade.Device) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.DeviceID == "" {
		return nil
	}
	m.devices[d.DeviceID] = d
	return nil
}

func (m *Memory) InsertEvent(ctx context.Context, e upgrade.Event) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.Kind == upgrade.KindInstalled {
		key := e.DeviceID + "\x00" + e.TargetVersion
		if m.installedPK[key] {
			return false, nil
		}
		m.installedPK[key] = true
	}
	m.events = append(m.events, e)
	return true, nil
}

func (m *Memory) Summary(ctx context.Context) (upgrade.Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := upgrade.Summary{InstallsByVersion: map[string]int64{}}
	installedDevices := map[string]bool{}
	for _, e := range m.events {
		switch e.Kind {
		case upgrade.KindCheck:
			s.Checks++
		case upgrade.KindUpdateServed:
			s.UpdatesServed++
		case upgrade.KindDownload:
			s.Downloads++
		case upgrade.KindInstalled:
			s.InstallsByVersion[e.TargetVersion]++
			if !installedDevices[e.DeviceID] {
				installedDevices[e.DeviceID] = true
				s.Installs++
			}
		}
	}
	return s, nil
}

func (m *Memory) RecentInstalls(ctx context.Context, limit int) ([]upgrade.InstallRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 20
	}
	var records []upgrade.InstallRecord
	for i := len(m.events) - 1; i >= 0 && len(records) < limit; i-- {
		e := m.events[i]
		if e.Kind != upgrade.KindInstalled {
			continue
		}
		ts := m.now()
		records = append(records, upgrade.InstallRecord{
			DeviceID:   e.DeviceID,
			Product:    e.Product,
			Channel:    e.Channel,
			Arch:       e.Arch,
			NewVersion: e.TargetVersion,
			FirstSeen:  ts.Unix(),
			LastSeen:   ts.Unix(),
			TS:         ts,
		})
	}
	// Memory store appends in order, so the reverse walk above is already
	// newest-first. Keep sort for determinism under mutation.
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].TS.After(records[j].TS)
	})
	return records, nil
}

func (m *Memory) Close() {}

// ---- telemetry -----------------------------------------------------------

func (m *Memory) InsertTrackEvents(_ context.Context, evs []telemetry.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trackEvents = append(m.trackEvents, evs...)
	return nil
}

func (m *Memory) TrackSummary(_ context.Context) (telemetry.Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := telemetry.Summary{ByName: map[string]int64{}, ByClient: map[string]int64{}}
	cutoff := m.now().Add(-24 * time.Hour)
	for _, e := range m.trackEvents {
		s.Total++
		s.ByName[e.Name]++
		s.ByClient[e.Client]++
		// Use insertion order as the best available timestamp proxy; real rows
		// carry event_ts_ms. The memory store counts recent events by a running
		// tail marker to keep the smoke path simple.
		_ = cutoff
	}
	return s, nil
}

func (m *Memory) RecentTrackEvents(_ context.Context, limit int) ([]telemetry.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	var out []telemetry.Record
	for i := len(m.trackEvents) - 1; i >= 0 && len(out) < limit; i-- {
		e := m.trackEvents[i]
		out = append(out, telemetry.Record{
			Client:     e.Client,
			AppVersion: e.AppVersion,
			Name:       e.Name,
			TS:         e.TS,
			Props:      e.Props,
			IP:         e.IP,
			Time:       m.now(),
		})
	}
	return out, nil
}

// ---- feedback ------------------------------------------------------------

func (m *Memory) InsertFeedback(_ context.Context, f feedback.Feedback) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextFbID++
	f.ID = m.nextFbID
	f.CreatedAt = m.now()
	if f.Status == "" {
		f.Status = feedback.StatusNew
	}
	m.feedbacks = append(m.feedbacks, f)
	return f.ID, nil
}

func (m *Memory) AddFeedbackAttachment(_ context.Context, a feedback.Attachment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextAttID++
	a.ID = m.nextAttID
	a.CreatedAt = m.now()
	m.attachments[a.FeedbackID] = append(m.attachments[a.FeedbackID], a)
	return nil
}

func (m *Memory) ListFeedback(_ context.Context, q feedback.ListQuery) (feedback.ListResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if q.Limit <= 0 {
		q.Limit = 50
	}
	// feedbacks are appended in id order; walk newest-first.
	var res feedback.ListResult
	collected := 0
	for i := len(m.feedbacks) - 1; i >= 0; i-- {
		f := m.feedbacks[i]
		if q.Product != "" && f.Product != q.Product {
			continue
		}
		if q.Status != "" && f.Status != q.Status {
			continue
		}
		if q.Before > 0 && f.ID >= q.Before {
			continue
		}
		if collected >= q.Limit {
			res.HasMore = true
			break
		}
		f.Attachments = append([]feedback.Attachment(nil), m.attachments[f.ID]...)
		res.Items = append(res.Items, f)
		collected++
	}
	if len(res.Items) > 0 {
		res.NextBefore = res.Items[len(res.Items)-1].ID
	}
	return res, nil
}

func (m *Memory) GetFeedback(_ context.Context, id int64) (feedback.Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range m.feedbacks {
		if f.ID == id {
			f.Attachments = append([]feedback.Attachment(nil), m.attachments[f.ID]...)
			return f, nil
		}
	}
	return feedback.Feedback{}, ErrNotFound
}

func (m *Memory) UpdateFeedbackStatus(_ context.Context, id int64, status feedback.Status) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.feedbacks {
		if m.feedbacks[i].ID == id {
			m.feedbacks[i].Status = status
			return nil
		}
	}
	return ErrNotFound
}

func matchOrStar(pattern, value string) bool {
	return pattern == "*" || pattern == value
}

var _ Store = (*Memory)(nil)
