package store

import (
	"context"
	"testing"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

func TestMemoryInstalledDedupe(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	ev := upgrade.Event{DeviceID: "d1", Kind: upgrade.KindInstalled, TargetVersion: "2.0.0.0"}

	first, err := m.InsertEvent(ctx, ev)
	if err != nil || !first {
		t.Fatalf("first insert = %v, %v; want true, nil", first, err)
	}
	second, err := m.InsertEvent(ctx, ev)
	if err != nil || second {
		t.Fatalf("second insert = %v, %v; want false, nil (deduped)", second, err)
	}

	// A different target version for the same device is a new install.
	if got, _ := m.InsertEvent(ctx, upgrade.Event{DeviceID: "d1", Kind: upgrade.KindInstalled, TargetVersion: "3.0.0.0"}); !got {
		t.Error("different target version must not be deduped")
	}
}

func TestMemorySummary(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindCheck, DeviceID: "d1"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindCheck, DeviceID: "d2"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindUpdateServed, DeviceID: "d1"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindDownload, DeviceID: "d1"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindInstalled, DeviceID: "d1", TargetVersion: "2.0.0.0"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindInstalled, DeviceID: "d2", TargetVersion: "2.0.0.0"})

	s, err := m.Summary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Checks != 2 || s.UpdatesServed != 1 || s.Downloads != 1 || s.Installs != 2 {
		t.Errorf("summary = %+v", s)
	}
	if s.InstallsByVersion["2.0.0.0"] != 2 {
		t.Errorf("installs_by_version[2.0.0.0] = %d, want 2", s.InstallsByVersion["2.0.0.0"])
	}
}

func TestMemoryRecentInstallsNewestFirst(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindInstalled, DeviceID: "d1", TargetVersion: "2.0.0.0"})
	_, _ = m.InsertEvent(ctx, upgrade.Event{Kind: upgrade.KindInstalled, DeviceID: "d2", TargetVersion: "3.0.0.0"})

	recs, err := m.RecentInstalls(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("len = %d, want 2", len(recs))
	}
	if recs[0].DeviceID != "d2" {
		t.Errorf("first record = %s, want d2 (newest first)", recs[0].DeviceID)
	}
}
