package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// reportRequest is the POST /api/v1/report body sent by the client after an
// install (or, optionally, at download time for the funnel).
type reportRequest struct {
	DeviceID   string `json:"device_id"`
	Product    string `json:"product"`
	Channel    string `json:"channel"`
	Arch       string `json:"arch"`
	Phase      string `json:"phase"`
	OldVersion string `json:"old_version"`
	NewVersion string `json:"new_version"`
	TS         int64  `json:"ts"`
}

// handleReport implements POST /api/v1/report. It deduplicates installed
// reports per (device_id, new_version) and is idempotent.
func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	var req reportRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad json")
		return
	}

	if req.DeviceID == "" || req.NewVersion == "" {
		writeError(w, http.StatusBadRequest, "device_id and new_version are required")
		return
	}

	var kind upgrade.EventKind
	switch req.Phase {
	case "installed":
		kind = upgrade.KindInstalled
	case "download":
		kind = upgrade.KindDownload
	case "": // tolerate clients that omit phase: default to installed
		kind = upgrade.KindInstalled
	default:
		writeError(w, http.StatusBadRequest, `phase must be "installed" or "download"`)
		return
	}

	ctx := r.Context()
	ip := clientIP(r)
	ua := r.Header.Get("User-Agent")
	if prod := productFromUA(ua); req.Product == "" {
		req.Product = prod
	}
	if req.Product == "" {
		req.Product = "app"
	}
	if req.Channel == "" {
		req.Channel = "stable"
	}

	inserted, err := s.store.InsertEvent(ctx, upgrade.Event{
		DeviceID:       req.DeviceID,
		Product:        req.Product,
		Channel:        req.Channel,
		Arch:           req.Arch,
		Kind:           kind,
		CurrentVersion: req.OldVersion,
		TargetVersion:  req.NewVersion,
		IP:             ip,
		UserAgent:      ua,
	})
	if err != nil {
		s.log.Error("insert report event failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	// An installed report also advances the device's tracked last_version.
	if kind == upgrade.KindInstalled {
		if err := s.store.UpsertDevice(ctx, upgrade.Device{
			DeviceID:    req.DeviceID,
			Product:     req.Product,
			Channel:     req.Channel,
			Arch:        req.Arch,
			LastVersion: req.NewVersion,
			IP:          ip,
			UserAgent:   ua,
		}); err != nil {
			s.log.Warn("upsert device on installed report failed", "did", req.DeviceID, "err", err)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dup": !inserted})
}
