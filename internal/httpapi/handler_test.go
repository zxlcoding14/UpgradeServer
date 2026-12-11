package httpapi

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zxlcoding14/upgradeserver/internal/store"
	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

func newTestServer(t *testing.T, st store.Store, signer *upgrade.Signer, adminToken string) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, signer, adminToken, log)
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)
	return ts
}

func testSigner(t *testing.T) *upgrade.Signer {
	t.Helper()
	key, err := upgrade.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	s, err := upgrade.NewSigner(pemBytes, "k1")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestManifestNoneWhenNoReleases(t *testing.T) {
	ts := newTestServer(t, store.NewMemory(), testSigner(t), "")
	res := get(t, ts.URL+"/api/v1/manifest?channel=stable&v=1.0.0.0&arch=x64&did=d1&product=IDPhoto")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	var m manifestJSON
	dec := json.NewDecoder(res.Body)
	_ = dec.Decode(&m)
	if m.Strategy != string(upgrade.StrategyNone) {
		t.Errorf("strategy = %q, want none", m.Strategy)
	}
	if res.Header.Get("X-Upgrade-Signature") == "" {
		t.Error("expected signature header on a signed manifest")
	}
}

func TestManifestServesUpdateAndCounts(t *testing.T) {
	st := store.NewMemory()
	st.Seed(upgrade.Release{
		Product:  "IDPhoto",
		Channel:  "stable",
		Arch:     "x64",
		Version:  "2.0.0.0",
		Strategy: upgrade.StrategyForce,
		URL:      "https://cdn.example.com/IDPhoto-2.0.0.0.exe",
		SHA256:   "abcdef",
		Size:     1234,
		Rollout:  100,
		Active:   true,
	})
	ts := newTestServer(t, st, testSigner(t), "")

	res := get(t, ts.URL+"/api/v1/manifest?channel=stable&v=1.0.0.0&arch=x64&did=d1&product=IDPhoto")
	var m manifestJSON
	_ = json.NewDecoder(res.Body).Decode(&m)
	if m.Version != "2.0.0.0" || m.Strategy != string(upgrade.StrategyForce) {
		t.Fatalf("manifest = %+v", m)
	}

	// A "check" event and an "update_served" event should now be counted.
	sum, _ := st.Summary(context.Background())
	if sum.Checks != 1 || sum.UpdatesServed != 1 {
		t.Errorf("summary = %+v, want checks=1 updates_served=1", sum)
	}
}

func TestManifestCurrentVersionGetsNone(t *testing.T) {
	st := store.NewMemory()
	st.Seed(upgrade.Release{Product: "IDPhoto", Channel: "stable", Arch: "x64", Version: "2.0.0.0", Strategy: upgrade.StrategyPrompt, URL: "u", Rollout: 100, Active: true})
	ts := newTestServer(t, st, testSigner(t), "")

	res := get(t, ts.URL+"/api/v1/manifest?channel=stable&v=2.0.0.0&arch=x64&did=d1&product=IDPhoto")
	var m manifestJSON
	_ = json.NewDecoder(res.Body).Decode(&m)
	if m.Strategy != string(upgrade.StrategyNone) {
		t.Errorf("strategy = %q, want none (already latest)", m.Strategy)
	}
}

func TestReportInstalledIdempotent(t *testing.T) {
	st := store.NewMemory()
	ts := newTestServer(t, st, nil, "")

	body := []byte(`{"device_id":"d1","product":"IDPhoto","phase":"installed","new_version":"2.0.0.0"}`)
	payload := func() (status int, data map[string]any) {
		res := post(t, ts.URL+"/api/v1/report", body)
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}

	st1, m1 := payload()
	if st1 != http.StatusOK || m1["dup"] != false {
		t.Fatalf("first report = %d %v", st1, m1)
	}
	st2, m2 := payload()
	if st2 != http.StatusOK || m2["dup"] != true {
		t.Fatalf("second report = %d %v, want dup=true", st2, m2)
	}

	sum, _ := st.Summary(context.Background())
	if sum.Installs != 1 {
		t.Errorf("installs = %d, want 1 after one deduped report", sum.Installs)
	}
}

func TestReportRejectsBadJSON(t *testing.T) {
	ts := newTestServer(t, store.NewMemory(), nil, "")
	res := post(t, ts.URL+"/api/v1/report", []byte(`{not json`))
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", res.StatusCode)
	}
}

func TestStatsRequiresAdmin(t *testing.T) {
	ts := newTestServer(t, store.NewMemory(), nil, "secret")

	if res := get(t, ts.URL+"/api/v1/stats/summary"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", res.StatusCode)
	}

	// Wrong prefix must not authenticate even when the suffix equals the token.
	if res := getAuth(t, ts.URL+"/api/v1/stats/summary", "Xxxxxxxsecret"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong prefix: status = %d, want 401", res.StatusCode)
	}

	res := getAuth(t, ts.URL+"/api/v1/stats/summary", "Bearer secret")
	if res.StatusCode != http.StatusOK {
		t.Errorf("with token: status = %d, want 200", res.StatusCode)
	}
}

func TestStatsDisabledWithoutToken(t *testing.T) {
	ts := newTestServer(t, store.NewMemory(), nil, "")
	if res := get(t, ts.URL+"/api/v1/stats/summary"); res.StatusCode != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501 (disabled)", res.StatusCode)
	}
}

func TestHealthAndReady(t *testing.T) {
	ts := newTestServer(t, store.NewMemory(), nil, "")
	if res := get(t, ts.URL+"/healthz"); res.StatusCode != http.StatusOK {
		t.Errorf("/healthz = %d", res.StatusCode)
	}
	if res := get(t, ts.URL+"/readyz"); res.StatusCode != http.StatusOK {
		t.Errorf("/readyz = %d (memory store always ready)", res.StatusCode)
	}
}

// get performs a GET with the client's User-Agent contract.
func get(t *testing.T, url string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "Upgrade/IDPhoto/1.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func getAuth(t *testing.T, url, auth string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func post(t *testing.T, url string, body []byte) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Upgrade/IDPhoto/1.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}
