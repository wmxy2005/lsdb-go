package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSystemPlayerRoutesRequireAuthAndLocalClient(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	t.Setenv("LSDB_CMD_SKIP_AUTH", "true")
	scripts := filepath.Join(tmp, "scripts")
	t.Setenv("LSDB_CMD_SCRIPT_DIR", scripts)
	ext := ".sh"
	if runtime.GOOS == "windows" {
		ext = ".ps1"
	}
	directory := filepath.Join(scripts, runtime.GOOS)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "playvideo"+ext), []byte("# no native playback in tests\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db, _ := srv.DB.DB(); db.Close() }()
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	token := registerAndLogin(t, srv)
	request := func(method, path, body, auth, remote, forwarded string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		if forwarded != "" {
			req.Header.Set("X-Forwarded-For", forwarded)
		}
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	request("GET", "/api/system-player/availability", "", "", "127.0.0.1:1234", "", 401)
	request("POST", "/api/items/1/system-play", `{"source":"trailer"}`, "", "127.0.0.1:1234", "", 401)
	w := request("GET", "/api/system-player/availability", "", token, "127.0.0.1:1234", "", 200)
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("availability must not be persisted by HTTP caches")
	}
	var result struct {
		Data struct {
			Available bool `json:"available"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.Data.Available {
		t.Fatalf("local availability: %v %s", err, w.Body.String())
	}
	request("POST", "/api/items/1/system-play", `{"source":"trailer"}`, token, "192.0.2.1:1234", "127.0.0.1", 403)
	request("POST", "/api/items/1/system-play", `{"source":"trailer"}`, token, "127.0.0.1:1234", "192.0.2.1", 403)
	request("POST", "/api/cmd/playvideo?path=clip.mp4", "", token, "192.0.2.1:1234", "", 400)
}
