// Package httpapi wires the HTTP endpoints to the store and signer.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/zxlcoding14/upgradeserver/internal/filestore"
	"github.com/zxlcoding14/upgradeserver/internal/pii"
	"github.com/zxlcoding14/upgradeserver/internal/store"
	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

// Server holds shared dependencies for all handlers.
type Server struct {
	store      store.Store
	signer     *upgrade.Signer
	adminToken string
	log        *slog.Logger
	files      filestore.Store
	pii        *pii.Cipher
	maxBody    int64
	maxFile    int64
}

// Options carries the optional dependencies beyond the core store/signer.
type Options struct {
	Files   filestore.Store // nil disables attachment upload (still lists metadata)
	PII     *pii.Cipher     // nil disables contact-field encryption
	MaxBody int64           // multipart cap for POST /feedback; 0 = default
	MaxFile int64           // per-attachment cap; 0 = default
}

// New returns a Server. signer may be nil to serve unsigned manifests.
func New(st store.Store, signer *upgrade.Signer, adminToken string, log *slog.Logger) *Server {
	return NewWithOptions(st, signer, adminToken, log, Options{})
}

// NewWithOptions is New with the optional feedback/telemetry dependencies.
func NewWithOptions(st store.Store, signer *upgrade.Signer, adminToken string, log *slog.Logger, opts Options) *Server {
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = 25 << 20
	}
	maxFile := opts.MaxFile
	if maxFile <= 0 {
		maxFile = 20 << 20
	}
	return &Server{
		store: st, signer: signer, adminToken: adminToken, log: log,
		files: opts.Files, pii: opts.PII, maxBody: maxBody, maxFile: maxFile,
	}
}

// Routes builds the mux with method routing and middleware.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /api/v1/manifest", s.handleManifest)
	mux.HandleFunc("POST /api/v1/report", s.handleReport)
	mux.HandleFunc("POST /api/v1/track", s.handleTrack)
	mux.HandleFunc("POST /api/v1/feedback", s.handleFeedbackSubmit)
	mux.HandleFunc("GET /api/v1/feedback", s.requireAdmin(s.handleFeedbackList))
	mux.HandleFunc("GET /api/v1/feedback/{id}", s.requireAdmin(s.handleFeedbackGet))
	mux.HandleFunc("PATCH /api/v1/feedback/{id}", s.requireAdmin(s.handleFeedbackStatus))
	mux.HandleFunc("GET /api/v1/feedback/{id}/attachment/{n}", s.requireAdmin(s.handleFeedbackAttachment))
	mux.HandleFunc("GET /api/v1/track/summary", s.requireAdmin(s.handleTrackSummary))
	mux.HandleFunc("GET /api/v1/stats/summary", s.requireAdmin(s.handleStatsSummary))

	return s.recover(s.logReq(mux))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// manifestJSON is the client contract. Field order is intentional: the client
// parser is order-agnostic, but a stable order keeps a signed body byte-stable.
type manifestJSON struct {
	Version     string `json:"version"`
	Strategy    string `json:"strategy"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	Channel     string `json:"channel"`
	MinVersion  string `json:"min_version"`
	ChangelogCN string `json:"changelog_cn"`
	ChangelogEN string `json:"changelog_en"`
	NotesURL    string `json:"notes_url"`
}

func buildManifest(r upgrade.Release) manifestJSON {
	return manifestJSON{
		Version:     r.Version,
		Strategy:    string(r.Strategy),
		URL:         r.URL,
		SHA256:      r.SHA256,
		Size:        r.Size,
		Channel:     r.Channel,
		MinVersion:  r.MinVersion,
		ChangelogCN: r.ChangelogCN,
		ChangelogEN: r.ChangelogEN,
		NotesURL:    r.NotesURL,
	}
}

func buildNoneManifest(current, channel string) manifestJSON {
	v := current
	if v == "" {
		v = "0.0.0.0"
	}
	return manifestJSON{Version: v, Strategy: string(upgrade.StrategyNone), Channel: channel}
}

// clientIP returns the source IP, honoring reverse-proxy headers.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			xff = xff[:i]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xr := r.Header.Get("X-Real-IP"); xr != "" {
		return strings.TrimSpace(xr)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// productFromUA extracts the client name from "Upgrade/{client}/{ver}".
func productFromUA(ua string) string {
	if ua == "" || !strings.HasPrefix(ua, "Upgrade/") {
		return ""
	}
	rest := strings.TrimPrefix(ua, "Upgrade/")
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return rest[:i]
	}
	return rest
}

// nowUnix returns the current unix time; factored for testability.
var nowUnix = func() int64 { return time.Now().Unix() }
