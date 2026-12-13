package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchSettingsManualImport(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db, _ := srv.DB.DB(); db.Close() }()
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO items(id,name,title) VALUES (3,'unrelated-item','Manual choice'),(4,'auto-004','Automatic choice')`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(tmp, "root")
	for _, folder := range []string{"manual", "auto-004"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	token := registerAndLogin(t, srv)
	request := func(method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, w.Code, status, w.Body.String())
		}
		var result struct {
			Data map[string]any `json:"data"`
		}
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result.Data
	}
	encoded, _ := json.Marshal(map[string]any{"paths": []string{root}})
	request(http.MethodPut, "/api/settings/items-match", string(encoded), 200)
	for _, test := range []struct {
		body   string
		status int
	}{
		{`{"matches":[{"folder":"manual","itemId":3}]}`, 409},
		{`{"matches":[{"folder":"manual","itemId":3,"manual":false}]}`, 409},
		{`{"matches":[{"folder":"manual","itemId":3,"manual":"true"}]}`, 400},
		{`{"matches":[{"folder":"../outside","itemId":3,"manual":true}]}`, 400},
		{`{"matches":[{"folder":"manual/child","itemId":3,"manual":true}]}`, 400},
		{`{"matches":[{"folder":"offline","itemId":3,"manual":true}]}`, 409},
		{`{"matches":[{"folder":"manual","itemId":999999,"manual":true}]}`, 409},
		{`{"matches":[{"folder":"manual","itemId":3,"manual":true},{"folder":"auto-004","itemId":3}]}`, 409},
		{`{"matches":[{"folder":"auto-004","itemId":4},{"folder":"manual","itemId":999999,"manual":true}]}`, 409},
	} {
		request(http.MethodPost, "/api/items-match/import", test.body, test.status)
		var count int64
		if err := srv.DB.Table("items_match").Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("invalid batch must leave no associations: count=%d error=%v", count, err)
		}
	}
	body := `{"matches":[{"folder":"manual","itemId":3,"manual":true},{"folder":"manual","itemId":3,"manual":true},{"folder":"auto-004","itemId":4}]}`
	result := request(http.MethodPost, "/api/items-match/import", body, 200)
	if result["added"] != float64(2) || result["skipped"] != float64(1) {
		t.Fatalf("unexpected import result: %#v", result)
	}
	result = request(http.MethodPost, "/api/items-match/import", body, 200)
	if result["added"] != float64(0) || result["skipped"] != float64(3) {
		t.Fatalf("retry must skip imported folders: %#v", result)
	}
	page := request(http.MethodGet, "/api/items-match", "", 200)
	if page["total"] != float64(2) {
		t.Fatalf("unexpected associations: %#v", page)
	}
	for _, raw := range page["list"].([]any) {
		if raw.(map[string]any)["filesInside"] != float64(0) {
			t.Fatal("new associations must start with zero files")
		}
	}
}
