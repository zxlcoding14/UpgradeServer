// Package upgrade holds the domain model for the upgrade-check service:
// releases, devices, events, and the version/rollout/signing rules that mirror
// the DuilibCommon Upgrade.dll client exactly.
package upgrade

import "time"

// Strategy mirrors the client's manifest "strategy" strings. Note the client
// spells the forced-update string "force" (not "forced").
type Strategy string

const (
	StrategyNone   Strategy = "none"
	StrategyPrompt Strategy = "prompt"
	StrategyForce  Strategy = "force"
	StrategySilent Strategy = "silent"
)

func (s Strategy) Valid() bool {
	return s == StrategyNone || s == StrategyPrompt || s == StrategyForce || s == StrategySilent
}

// Release is one deployable version of one product/channel/arch.
type Release struct {
	ID          int64     `json:"id,omitempty"`
	Product     string    `json:"product"`
	Channel     string    `json:"channel"`
	Arch        string    `json:"arch"`
	Version     string    `json:"version"`
	Strategy    Strategy  `json:"strategy"`
	URL         string    `json:"url"`
	SHA256      string    `json:"sha256"`
	Size        int64     `json:"size"`
	MinVersion  string    `json:"min_version"`
	ChangelogCN string    `json:"changelog_cn"`
	ChangelogEN string    `json:"changelog_en"`
	NotesURL    string    `json:"notes_url"`
	Rollout     int       `json:"rollout"`
	Active      bool      `json:"active"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

// Device is the deduplicated identity of a caller, keyed by its stable
// device_id (a client-generated, persisted UUID).
type Device struct {
	DeviceID    string `json:"device_id"`
	Product     string `json:"product"`
	Channel     string `json:"channel"`
	Arch        string `json:"arch"`
	LastVersion string `json:"last_version"`
	IP          string `json:"ip,omitempty"`
	UserAgent   string `json:"user_agent,omitempty"`
}

// EventKind is the value of events.kind.
type EventKind string

const (
	KindCheck        EventKind = "check"
	KindUpdateServed EventKind = "update_served"
	KindDownload     EventKind = "download"
	KindInstalled    EventKind = "installed"
)

// Event is one entry in the funnel: check -> update_served -> download -> installed.
type Event struct {
	DeviceID       string    `json:"device_id"`
	Product        string    `json:"product"`
	Channel        string    `json:"channel"`
	Arch           string    `json:"arch"`
	Kind           EventKind `json:"kind"`
	CurrentVersion string    `json:"current_version"`
	TargetVersion  string    `json:"target_version"`
	IP             string    `json:"ip,omitempty"`
	UserAgent      string    `json:"user_agent,omitempty"`
}

// Summary is the aggregate statistics shape returned by the stats endpoint.
type Summary struct {
	Checks            int64            `json:"checks"`
	UpdatesServed     int64            `json:"updates_served"`
	Downloads         int64            `json:"downloads"`
	Installs          int64            `json:"installs"` // distinct devices
	InstallsByVersion map[string]int64 `json:"installs_by_version"`
}

// InstallRecord is one "already upgraded" user, for later statistics.
type InstallRecord struct {
	DeviceID   string    `json:"device_id"`
	Product    string    `json:"product"`
	Channel    string    `json:"channel"`
	Arch       string    `json:"arch"`
	NewVersion string    `json:"new_version"`
	FirstSeen  int64     `json:"first_seen"` // unix seconds
	LastSeen   int64     `json:"last_seen"`
	TS         time.Time `json:"ts"`
}
