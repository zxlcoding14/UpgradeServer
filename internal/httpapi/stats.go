package httpapi

import (
	"net/http"
)

// handleStatsSummary implements GET /api/v1/stats/summary (admin-only).
func (s *Server) handleStatsSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	summary, err := s.store.Summary(ctx)
	if err != nil {
		s.log.Error("summary query failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	limit := 50
	recent, err := s.store.RecentInstalls(ctx, limit)
	if err != nil {
		s.log.Error("recent installs query failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary":         summary,
		"recent_installs": recent,
	})
}
