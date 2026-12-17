// Package telemetry holds the domain types for the client-side analytics
// pipeline (DuiLib/Utils/EventTelemetry.cpp). The client POSTs batches of named
// events; this package mirrors that wire shape and the stored record shape.
package telemetry

import "time"

// TrackBatch is the wire contract of POST /api/v1/track. It matches the body
// built by EventTelemetry.cpp BuildBody exactly:
//
//	{"client":"myscreenshot","app_version":"1.0.0.0",
//	 "events":[{"name":"btn_save","ts":1734...,"props":{"k":"v"}}]}
type TrackBatch struct {
	Client     string       `json:"client"`
	AppVersion string       `json:"app_version"`
	Events     []TrackEvent `json:"events"`
}

// TrackEvent is one named analytics event inside a batch.
type TrackEvent struct {
	Name  string            `json:"name"`
	TS    int64             `json:"ts"` // epoch ms (UTC); 0 = server now
	Props map[string]string `json:"props,omitempty"`
}

// Event is one persisted track row, annotated with the transport metadata.
type Event struct {
	Client     string
	AppVersion string
	Name       string
	TS         int64 // epoch ms
	Props      map[string]string
	IP         string
	UserAgent  string
}

// Summary is the aggregate returned by the admin track endpoint.
type Summary struct {
	Total    int64            `json:"total"`
	Last24h  int64            `json:"last_24h"`
	ByName   map[string]int64 `json:"by_name"`
	ByClient map[string]int64 `json:"by_client"`
}

// Record is a recent track event serialized for the admin endpoint.
type Record struct {
	Client     string            `json:"client"`
	AppVersion string            `json:"app_version"`
	Name       string            `json:"name"`
	TS         int64             `json:"ts"`
	Props      map[string]string `json:"props,omitempty"`
	IP         string            `json:"ip,omitempty"`
	Time       time.Time         `json:"time"`
}
