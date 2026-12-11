package store

import (
	"context"
	"sort"
	"sync"
	"time"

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
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		devices:     make(map[string]upgrade.Device),
		installedPK: make(map[string]bool),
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

func matchOrStar(pattern, value string) bool {
	return pattern == "*" || pattern == value
}

var _ Store = (*Memory)(nil)
