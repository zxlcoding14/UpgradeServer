package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zxlcoding14/upgradeserver/internal/feedback"
	"github.com/zxlcoding14/upgradeserver/internal/store"
)

const maxFeedbackContent = 10000 // chars

// timeNow is factored for testability.
var timeNow = func() time.Time { return time.Now() }

// handleFeedbackSubmit implements POST /api/v1/feedback. It accepts a multipart
// form with text fields (content required; contact fields optional) plus
// attachments under screenshot[] / video[]. Contact fields are encrypted at
// rest via the configured PII cipher. Returns the new ticket id.
func (s *Server) handleFeedbackSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBody)
	if err := r.ParseMultipartForm(s.maxBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form (or too large)")
		return
	}
	defer r.MultipartForm.RemoveAll()

	form := r.MultipartForm.Value
	content := firstForm(form, "content")
	if strings.TrimSpace(content) == "" {
		writeError(w, http.StatusBadRequest, "content is required")
		return
	}
	if len(content) > maxFeedbackContent {
		writeError(w, http.StatusBadRequest, "content too long")
		return
	}

	ctx := r.Context()
	ip := clientIP(r)
	ua := r.Header.Get("User-Agent")
	product := defaultStr(firstForm(form, "product"), productFromUA(ua))
	if product == "" {
		product = "app"
	}

	// Encrypt contact fields before they ever touch the store.
	phone, err := s.encryptPII(firstForm(form, "contact_phone"))
	if err != nil {
		s.log.Error("pii encrypt phone failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	qq, err := s.encryptPII(firstForm(form, "contact_qq"))
	if err != nil {
		s.log.Error("pii encrypt qq failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	wechat, err := s.encryptPII(firstForm(form, "contact_wechat"))
	if err != nil {
		s.log.Error("pii encrypt wechat failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}

	fb := feedback.Feedback{
		DeviceID:      firstForm(form, "device_id"),
		Product:       product,
		Channel:       defaultStr(firstForm(form, "channel"), "stable"),
		Arch:          firstForm(form, "arch"),
		AppVersion:    firstForm(form, "app_version"),
		Content:       content,
		ContactPhone:  phone,
		ContactQQ:     qq,
		ContactWechat: wechat,
		Status:        feedback.StatusNew,
		IP:            ip,
		UserAgent:     ua,
	}

	id, err := s.store.InsertFeedback(ctx, fb)
	if err != nil {
		s.log.Error("insert feedback failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	// Attachments are best-effort per file: a rejected file is logged and
	// skipped without failing the ticket, since the text is the primary signal.
	formFiles := r.MultipartForm.File
	screenshots := formFiles["screenshot"]
	videos := formFiles["video"]
	if s.files == nil && (len(screenshots)+len(videos)) > 0 {
		s.log.Warn("feedback attachment dropped: filestore not configured",
			"count", len(screenshots)+len(videos))
	}
	for _, fh := range screenshots {
		s.storeAttachment(ctx, id, feedback.KindScreenshot, fh)
	}
	for _, fh := range videos {
		s.storeAttachment(ctx, id, feedback.KindVideo, fh)
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// storeAttachment sniffs, size-checks, persists and records one attachment.
// Failures are logged and ignored (the ticket itself already succeeded).
func (s *Server) storeAttachment(ctx context.Context, fbID int64, kind feedback.AttachmentKind, fh *multipart.FileHeader) {
	if s.files == nil {
		return
	}
	if fh.Size > s.maxFile {
		s.log.Warn("attachment rejected: too large", "name", fh.Filename, "size", fh.Size, "max", s.maxFile)
		return
	}

	file, err := fh.Open()
	if err != nil {
		s.log.Warn("attachment open failed", "name", fh.Filename, "err", err)
		return
	}
	defer file.Close()

	// Sniff magic bytes to validate the real format.
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	sniffKind, ext, ok := feedback.Sniff(head)
	if !ok || sniffKind != kind {
		s.log.Warn("attachment rejected: magic bytes mismatch", "name", fh.Filename, "declared", kind)
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		s.log.Warn("attachment seek failed", "name", fh.Filename, "err", err)
		return
	}

	key := storageKey(fbID, ext)

	// Hash while streaming into the filestore.
	h := sha256.New()
	size, err := s.files.Put(ctx, key, io.TeeReader(file, h))
	if err != nil {
		s.log.Warn("attachment store failed", "name", fh.Filename, "err", err)
		return
	}

	att := feedback.Attachment{
		FeedbackID: fbID,
		Kind:       kind,
		Filename:   fh.Filename,
		Mime:       feedback.MimeForKind(ext),
		Size:       size,
		StorageKey: key,
		SHA256:     hex.EncodeToString(h.Sum(nil)),
	}
	if err := s.store.AddFeedbackAttachment(ctx, att); err != nil {
		s.log.Warn("attachment record failed", "name", fh.Filename, "err", err)
	}
}

// handleFeedbackList implements GET /api/v1/feedback (admin-only).
func (s *Server) handleFeedbackList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := feedback.ListQuery{
		Product: q.Get("product"),
		Status:  feedback.Status(q.Get("status")),
	}
	if query.Status != "" && !query.Status.Valid() {
		writeError(w, http.StatusBadRequest, "invalid status")
		return
	}
	query.Limit, _ = strconv.Atoi(q.Get("limit"))
	if query.Limit <= 0 || query.Limit > 200 {
		query.Limit = 50
	}
	query.Before, _ = strconv.ParseInt(q.Get("before"), 10, 64)

	res, err := s.store.ListFeedback(r.Context(), query)
	if err != nil {
		s.log.Error("list feedback failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}

	s.decryptFeedbackSlice(res.Items)
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    res.Items,
		"has_more": res.HasMore,
		"next":     res.NextBefore,
	})
}

// handleFeedbackGet implements GET /api/v1/feedback/{id} (admin-only).
func (s *Server) handleFeedbackGet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	fb, err := s.store.GetFeedback(r.Context(), id)
	if err != nil {
		if err == store.ErrNotFound {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		s.log.Error("get feedback failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	s.decryptFeedback(&fb)
	writeJSON(w, http.StatusOK, fb)
}

// handleFeedbackStatus implements PATCH /api/v1/feedback/{id} (admin-only).
func (s *Server) handleFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad json")
		return
	}
	st := feedback.Status(body.Status)
	if !st.Valid() {
		writeError(w, http.StatusBadRequest, "status must be new|processing|resolved")
		return
	}
	if err := s.store.UpdateFeedbackStatus(r.Context(), id, st); err != nil {
		if err == store.ErrNotFound {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		s.log.Error("update feedback status failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

// handleFeedbackAttachment implements GET /api/v1/feedback/{id}/attachment/{n}
// (admin-only). It streams the file from the filestore.
func (s *Server) handleFeedbackAttachment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "bad attachment index")
		return
	}

	fb, err := s.store.GetFeedback(r.Context(), id)
	if err != nil {
		if err == store.ErrNotFound {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		s.log.Error("get feedback failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	if n >= len(fb.Attachments) {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	att := fb.Attachments[n]
	if s.files == nil {
		writeError(w, http.StatusServiceUnavailable, "filestore not configured")
		return
	}

	rc, err := s.files.Open(r.Context(), att.StorageKey)
	if err != nil {
		s.log.Error("open attachment failed", "key", att.StorageKey, "err", err)
		writeError(w, http.StatusNotFound, "attachment bytes missing")
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", att.Mime)
	w.Header().Set("Content-Length", strconv.FormatInt(att.Size, 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", sanitizeFilename(att.Filename)))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

// decryptFeedback decrypts the contact fields of one report in place.
func (s *Server) decryptFeedback(fb *feedback.Feedback) {
	if s.pii == nil {
		return
	}
	fb.ContactPhone, _ = s.pii.Decrypt(fb.ContactPhone)
	fb.ContactQQ, _ = s.pii.Decrypt(fb.ContactQQ)
	fb.ContactWechat, _ = s.pii.Decrypt(fb.ContactWechat)
}

// encryptPII encrypts a single contact value, no-op when PII is disabled.
func (s *Server) encryptPII(plaintext string) (string, error) {
	if s.pii == nil {
		return plaintext, nil
	}
	return s.pii.Encrypt(plaintext)
}

func (s *Server) decryptFeedbackSlice(items []feedback.Feedback) {
	for i := range items {
		s.decryptFeedback(&items[i])
	}
}

func firstForm(m map[string][]string, key string) string {
	if v := m[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, `"`, "")
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	return name
}

// storageKey builds a per-product, per-day attachment key. The filename's
// extension is preserved; the content is validated separately by Sniff.
func storageKey(fbID int64, ext string) string {
	return fmt.Sprintf("feedback/%s/%d-%d.%s", timeNow().Format("2006-01"), fbID, timeNow().UnixNano(), ext)
}
