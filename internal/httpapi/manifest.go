package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// handleManifest implements GET /api/v1/manifest.
//
// Query: channel, v (current), arch, did (device_id), product. User-Agent must
// be "Upgrade/{client}/{ver}" and is used as the fallback product. It records a
// "check" event, records/refreshes the device, resolves the best release, and
// returns either a signed update manifest or strategy "none".
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	channel := defaultStr(q.Get("channel"), "stable")
	current := q.Get("v")
	arch := q.Get("arch")
	did := q.Get("did")
	ua := r.Header.Get("User-Agent")
	ip := clientIP(r)

	product := q.Get("product")
	if product == "" {
		product = productFromUA(ua)
	}
	if product == "" {
		product = "app"
	}

	ctx := r.Context()
	s.upsertTelemetry(ctx, did, product, channel, arch, current, ip, ua, upgrade.KindCheck, "")

	rels, err := s.store.Releases(ctx, product, channel, arch)
	if err != nil {
		s.log.Error("releases query failed", "err", err, "product", product, "channel", channel, "arch", arch)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	release, ok := upgrade.Resolve(rels, current, did)
	body := buildNoneManifest(current, channel)
	if ok {
		body = buildManifest(release)
		s.upsertTelemetry(ctx, did, product, channel, arch, current, ip, ua, upgrade.KindUpdateServed, release.Version)
	}

	out, err := json.Marshal(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}

	s.signAttach(w, out)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Upgrade-Version", body.Version)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

// signAttach adds detached-signature headers when a signer is configured.
// Signature and key id survive client/JSON parse separately from the body, so
// they never interfere with the client's manifest field parsing.
func (s *Server) signAttach(w http.ResponseWriter, body []byte) {
	if s.signer == nil {
		return
	}
	sig, err := s.signer.SignHex(body)
	if err != nil {
		s.log.Error("manifest signing failed", "err", err)
		return
	}
	w.Header().Set("X-Upgrade-Signature", sig)
	w.Header().Set("X-Upgrade-Key-Id", s.signer.KeyID())
}

// upsertTelemetry records a funnel event and refreshes the device row,
// best-effort: failures are logged and never fail the request.
func (s *Server) upsertTelemetry(ctx context.Context, did, product, channel, arch, current, ip, ua string, kind upgrade.EventKind, target string) {
	if _, err := s.store.InsertEvent(ctx, upgrade.Event{
		DeviceID:       did,
		Product:        product,
		Channel:        channel,
		Arch:           arch,
		Kind:           kind,
		CurrentVersion: current,
		TargetVersion:  target,
		IP:             ip,
		UserAgent:      ua,
	}); err != nil {
		s.log.Warn("insert event failed", "kind", kind, "err", err)
	}
	if err := s.store.UpsertDevice(ctx, upgrade.Device{
		DeviceID:    did,
		Product:     product,
		Channel:     channel,
		Arch:        arch,
		LastVersion: current,
		IP:          ip,
		UserAgent:   ua,
	}); err != nil {
		s.log.Warn("upsert device failed", "did", did, "err", err)
	}
}

func defaultStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
