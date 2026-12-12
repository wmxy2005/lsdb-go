package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

func TestItemMatchedVideoDetailsAndPlayback(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sqlDB, _ := srv.DB.DB(); sqlDB.Close() }()
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	token := registerAndLogin(t, srv)
	request := func(path, auth, byteRange string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		req.Header.Set("Accept-Encoding", "gzip")
		// JSON assertions below read plain bodies; only streaming requests need
		// to exercise gzip exclusion.
		if !strings.HasPrefix(path, "/api/matched-video") {
			req.Header.Del("Accept-Encoding")
		}
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		return w
	}
	details := func(id string) []service.VideoFile {
		t.Helper()
		w := request("/api/items/"+id+"?noTrack=1", token, "")
		if w.Code != http.StatusOK {
			t.Fatalf("details: status=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Data struct {
				VideoList []service.VideoFile `json:"videoList"`
				Trailer   *string             `json:"trailer"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Data.VideoList == nil {
			t.Fatal("videoList must always be an array")
		}
		if id == "1" && (resp.Data.Trailer == nil || *resp.Data.Trailer != "clip.mp4") {
			t.Fatal("existing trailer must be preserved")
		}
		return resp.Data.VideoList
	}
	if len(details("1")) != 0 {
		t.Fatal("optional table missing should return empty list")
	}
	root := filepath.Join(tmp, "matched-videos")
	folder := "匹配目录 #+"
	filename := "sub/demo #+.MP4"
	path := filepath.Join(root, folder, filepath.FromSlash(filename))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.Exec(`CREATE TABLE items_match(item_id INTEGER, folder TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.Exec("INSERT INTO items_match VALUES (1, ?), (2, ?)", folder, folder).Error; err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal([]string{root})
	settings := repository.NewSettingRepository(srv.DB)
	if err := settings.Set("items_match_list", string(value)); err != nil {
		t.Fatal(err)
	}
	videos := details("1")
	if len(videos) != 1 || videos[0].Name != folder+"/"+filename || strings.Contains(videos[0].URL, root) {
		t.Fatalf("unexpected videos: %+v", videos)
	}
	if len(details("2")) != 1 {
		t.Fatal("item without trailer must still return matched videos")
	}
	if w := request("/api/items?noTrack=1", token, ""); strings.Contains(w.Body.String(), "videoList") {
		t.Fatal("list requests must not scan matched videos")
	}
	videoURL := videos[0].URL
	if w := request(videoURL, "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth: %d", w.Code)
	}
	if w := request(videoURL+"&token=invalid", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid auth: %d", w.Code)
	}
	w := request(videoURL, token, "")
	if w.Code != http.StatusOK || w.Body.String() != "0123456789" || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("full playback: status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	w = request(videoURL+"&token="+url.QueryEscape(token), "", "bytes=2-5")
	if w.Code != http.StatusPartialContent || w.Body.String() != "2345" || w.Header().Get("Content-Range") != "bytes 2-5/10" || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("range playback: status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	for _, tc := range []struct {
		key, value string
		status     int
	}{
		{"filename", "../escape.mp4", 400},
		{"filename", "..\\escape.mp4", 400},
		{"filename", "/absolute.mp4", 400},
		{"filename", "C:\\absolute.mp4", 400},
		{"filename", "notes.txt", 400},
		{"filename", "missing.mp4", 404},
		{"itemId", "999", 404},
		{"itemId", "invalid", 400},
		{"folder", "unrelated", 404},
		{"root", "9", 404},
		{"root", "-1", 400},
	} {
		u, _ := url.Parse(videoURL)
		query := u.Query()
		query.Set(tc.key, tc.value)
		u.RawQuery = query.Encode()
		if w := request(u.String(), token, ""); w.Code != tc.status {
			t.Errorf("%+v: status=%d body=%s", tc, w.Code, w.Body.String())
		}
	}
	if err := settings.Set("items_match_list", "[]"); err != nil {
		t.Fatal(err)
	}
	if w := request(videoURL, token, ""); w.Code != http.StatusNotFound {
		t.Fatalf("removed root: %d", w.Code)
	}
	if err := settings.Set("items_match_list", string(value)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if w := request(videoURL, token, ""); w.Code != http.StatusNotFound || len(details("1")) != 0 {
		t.Fatalf("deleted video: %d", w.Code)
	}
}
