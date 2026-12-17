package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/zxlcoding14/upgradeserver/internal/telemetry"
)

// handleTrack implements POST /api/v1/track, the receiver for the DuiLib
// EventTelemetry client. The body is one batch; each named event becomes a
// track_events row. It is best-effort on the client side, so a malformed batch
// is rejected (400) rather than silently dropped.
func (s *Server) handleTrack(w http.ResponseWriter, r *http.Request) {
	var batch telemetry.TrackBatch
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&batch); err != nil {
		writeError(w, http.StatusBadRequest, "bad json")
		return
	}
	if batch.Client == "" {
		batch.Client = productFromUA(r.Header.Get("User-Agent"))
	}
	if batch.Client == "" {
		batch.Client = "app"
	}
	if len(batch.Events) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accepted": 0})
		return
	}

	ip := clientIP(r)
	ua := r.Header.Get("User-Agent")

	evs := make([]telemetry.Event, 0, len(batch.Events))
	for _, e := range batch.Events {
		if e.Name == "" {
			continue // skip nameless events; the client already does this
		}
		evs = append(evs, telemetry.Event{
			Client:     batch.Client,
			AppVersion: batch.AppVersion,
			Name:       e.Name,
			TS:         e.TS,
			Props:      e.Props,
			IP:         ip,
			UserAgent:  ua,
		})
	}

	if err := s.store.InsertTrackEvents(r.Context(), evs); err != nil {
		s.log.Error("insert track events failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accepted": len(evs)})
}

// handleTrackSummary implements GET /api/v1/track/summary (admin-only).
func (s *Server) handleTrackSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.store.TrackSummary(r.Context())
	if err != nil {
		s.log.Error("track summary query failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	recent, err := s.store.RecentTrackEvents(r.Context(), 50)
	if err != nil {
		s.log.Error("recent track events failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary":       sum,
		"recent_events": recent,
	})
}
