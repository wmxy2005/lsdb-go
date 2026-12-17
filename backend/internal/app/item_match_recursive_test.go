package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchSettingsRecursiveScanAndImport(t *testing.T) {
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
	if err := srv.DB.Exec(`INSERT INTO items(id,name,category,title) VALUES (3,'032026_01','10musume','Automatic'),(4,'071926-001','caribbeancom','Manual')`).Error; err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "root")
	automatic, manual := "071926-001/032026_01-10MU", "032026_01-10MU/unknown"
	for _, folder := range []string{automatic, manual} {
		directory := filepath.Join(root, filepath.FromSlash(folder))
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "video.MP4"), []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	token := registerAndLogin(t, srv)
	request := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		payload := ""
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			payload = string(encoded)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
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
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	request("PUT", "/api/settings/items-match", map[string]any{"paths": []string{root}}, 200)
	scan := request("POST", "/api/items-match/scan", nil, 200)
	if len(scan["folders"].([]any)) != 2 || len(scan["warnings"].([]any)) != 0 {
		t.Fatalf("unexpected recursive scan: %#v", scan)
	}
	for _, raw := range scan["folders"].([]any) {
		folder := raw.(map[string]any)
		candidates := folder["candidates"].([]any)
		switch folder["folder"] {
		case automatic:
			if len(candidates) != 1 || candidates[0].(map[string]any)["id"] != float64(3) {
				t.Fatalf("parent name affected matching: %#v", folder)
			}
		case manual:
			if len(candidates) != 0 {
				t.Fatalf("parent name matched an unknown child: %#v", folder)
			}
		default:
			t.Fatalf("container directory became a candidate: %#v", folder)
		}
	}
	importPairs := func(pairs []map[string]any, status int) map[string]any {
		return request("POST", "/api/items-match/import", map[string]any{"matches": pairs}, status)
	}
	importPairs([]map[string]any{{"folder": automatic, "itemId": 3}, {"folder": manual, "itemId": 3}}, 409)
	page := request("GET", "/api/items-match", nil, 200)
	if page["total"] != float64(0) {
		t.Fatal("invalid nested candidate did not roll back the batch")
	}
	importPairs([]map[string]any{{"folder": "../outside/nested", "itemId": 3, "manual": true}}, 400)
	importPairs([]map[string]any{{"folder": "missing/nested", "itemId": 3, "manual": true}}, 409)
	pairs := []map[string]any{
		{"folder": strings.ReplaceAll(automatic, "/", "\\"), "itemId": 3},
		{"folder": manual, "itemId": 4, "manual": true},
	}
	result := importPairs(pairs, 200)
	if result["added"] != float64(2) || result["skipped"] != float64(0) {
		t.Fatalf("nested import failed: %#v", result)
	}
	page = request("GET", "/api/items-match", nil, 200)
	if page["total"] != float64(2) {
		t.Fatalf("nested records missing: %#v", page)
	}
	for _, raw := range page["list"].([]any) {
		record := raw.(map[string]any)
		if (record["folder"] != automatic && record["folder"] != manual) || record["filesInside"] != float64(1) {
			t.Fatalf("nested path or statistics were lost: %#v", record)
		}
	}
	result = importPairs(pairs, 200)
	if result["added"] != float64(0) || result["skipped"] != float64(2) {
		t.Fatalf("nested retry was not idempotent: %#v", result)
	}
	scan = request("POST", "/api/items-match/scan", nil, 200)
	if len(scan["folders"].([]any)) != 0 || scan["skipped"] != float64(2) {
		t.Fatalf("existing nested folders were not excluded: %#v", scan)
	}
}
