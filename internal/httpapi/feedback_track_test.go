package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/zxlcoding14/upgradeserver/internal/filestore"
	"github.com/zxlcoding14/upgradeserver/internal/pii"
	"github.com/zxlcoding14/upgradeserver/internal/store"
)

func slogDiscard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestServerOpts(t *testing.T, st store.Store, adminToken string, opts Options) *httptest.Server {
	t.Helper()
	log := slogDiscard()
	ts := httptest.NewServer(NewWithOptions(st, nil, adminToken, log, opts).Routes())
	t.Cleanup(ts.Close)
	return ts
}

func TestTrackAcceptsBatch(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServerOpts(t, st, "", Options{})

	body := []byte(`{"client":"myscreenshot","app_version":"1.0.0.0","events":[{"name":"btn_save","ts":123,"props":{"k":"v"}},{"name":"open"}]}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/track", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Upgrade/MyScreenshot/1.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	var m map[string]any
	_ = json.NewDecoder(res.Body).Decode(&m)
	if m["accepted"] != float64(2) {
		t.Errorf("accepted = %v, want 2", m["accepted"])
	}

	sum, _ := st.TrackSummary(context.Background())
	if sum.Total != 2 || sum.ByName["btn_save"] != 1 || sum.ByClient["myscreenshot"] != 2 {
		t.Errorf("summary = %+v", sum)
	}
}

func TestTrackRejectsBadJSON(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServerOpts(t, st, "", Options{})
	res := post(t, ts.URL+"/api/v1/track", []byte(`{not json`))
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", res.StatusCode)
	}
}

func TestTrackSummaryRequiresAdmin(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServerOpts(t, st, "secret", Options{})
	if res := get(t, ts.URL+"/api/v1/track/summary"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", res.StatusCode)
	}
	if res := getAuth(t, ts.URL+"/api/v1/track/summary", "Bearer secret"); res.StatusCode != http.StatusOK {
		t.Errorf("with token: status = %d, want 200", res.StatusCode)
	}
}

func TestFeedbackSubmitAndView(t *testing.T) {
	st := store.NewMemory()
	files := filestore.NewDisk(t.TempDir())
	cipher, _ := pii.New("feedback-test-secret")
	ts := newTestServerOpts(t, st, "secret", Options{Files: files, PII: cipher})

	// Submit a multipart feedback with one screenshot and contact fields.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("product", "IDPhoto")
	_ = mw.WriteField("content", "导出图片后白屏")
	_ = mw.WriteField("contact_phone", "13800138000")
	_ = mw.WriteField("contact_qq", "10001")
	fw, _ := mw.CreateFormFile("screenshot", "shot.png")
	_, _ = fw.Write(pngMagic())
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/feedback", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", "Upgrade/IDPhoto/1.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("submit status = %d body=%s", res.StatusCode, body)
	}
	var sub map[string]any
	_ = json.NewDecoder(res.Body).Decode(&sub)
	id := int64(sub["id"].(float64))

	// The stored contact field must be encrypted, not the plaintext phone.
	stored, err := st.GetFeedback(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ContactPhone == "13800138000" {
		t.Fatal("contact field stored in plaintext despite PII cipher")
	}
	if len(stored.Attachments) != 1 || stored.Attachments[0].Kind != "screenshot" {
		t.Fatalf("attachments = %+v, want one screenshot", stored.Attachments)
	}

	// Admin list must decrypt the contact field back.
	listRes := getAuth(t, ts.URL+"/api/v1/feedback?product=IDPhoto", "Bearer secret")
	if listRes.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", listRes.StatusCode)
	}
	var list map[string]any
	_ = json.NewDecoder(listRes.Body).Decode(&list)
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	first := items[0].(map[string]any)
	if first["contact_phone"] != "13800138000" {
		t.Errorf("decrypted contact_phone = %v", first["contact_phone"])
	}

	// Admin detail (single) also decrypts.
	detRes := getAuth(t, ts.URL+"/api/v1/feedback/"+strconv.FormatInt(id, 10), "Bearer secret")
	if detRes.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d", detRes.StatusCode)
	}

	// Download the attachment.
	attRes := getAuth(t, ts.URL+"/api/v1/feedback/"+strconv.FormatInt(id, 10)+"/attachment/0", "Bearer secret")
	if attRes.StatusCode != http.StatusOK {
		t.Fatalf("attachment status = %d", attRes.StatusCode)
	}
	got, _ := io.ReadAll(attRes.Body)
	if !bytes.Equal(got, pngMagic()) {
		t.Errorf("attachment bytes mismatch")
	}

	// Change status.
	statusRes := patch(t, ts.URL+"/api/v1/feedback/"+strconv.FormatInt(id, 10), []byte(`{"status":"resolved"}`), "Bearer secret")
	if statusRes.StatusCode != http.StatusOK {
		t.Fatalf("status update = %d", statusRes.StatusCode)
	}
	after, _ := st.GetFeedback(context.Background(), id)
	if after.Status != "resolved" {
		t.Errorf("status = %q, want resolved", after.Status)
	}
}

func TestFeedbackRejectsMissingContent(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServerOpts(t, st, "secret", Options{Files: filestore.NewDisk(t.TempDir())})

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("product", "IDPhoto")
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/feedback", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (content required)", res.StatusCode)
	}
}

func TestFeedbackRequiresAdmin(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServerOpts(t, st, "secret", Options{})
	if res := get(t, ts.URL+"/api/v1/feedback"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", res.StatusCode)
	}
}

func pngMagic() []byte {
	// A minimal PNG signature + IHDR chunk is enough for the Sniff magic check.
	return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0, 'I', 'H', 'D', 'R'}
}

func patch(t *testing.T, url string, body []byte, auth string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPatch, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}
