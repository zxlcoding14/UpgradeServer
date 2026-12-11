package upgrade

import (
	"encoding/json"
	"testing"
)

// TestReleaseJSONRoundTrip locks in the snake_case wire mapping used by the
// seed file and admin tooling (regression for fields silently dropped when a
// struct lacks json tags).
func TestReleaseJSONRoundTrip(t *testing.T) {
	in := `{
		"product": "IDPhoto", "channel": "stable", "arch": "x64",
		"version": "2.0.0.0", "strategy": "force",
		"url": "https://cdn.example.com/setup.exe", "sha256": "aaaa",
		"size": 123456, "min_version": "1.0.0.0",
		"changelog_cn": "修复", "changelog_en": "fixes",
		"notes_url": "https://example.com/notes",
		"rollout": 50, "active": true
	}`
	var r Release
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	if r.MinVersion != "1.0.0.0" || r.ChangelogCN != "修复" || r.ChangelogEN != "fixes" || r.NotesURL != "https://example.com/notes" {
		t.Errorf("underscore fields not mapped: %+v", r)
	}
	if r.Strategy != StrategyForce || r.SHA256 != "aaaa" || r.Rollout != 50 {
		t.Errorf("basic fields not mapped: %+v", r)
	}
}
