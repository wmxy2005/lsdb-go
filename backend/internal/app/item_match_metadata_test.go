package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMatchFolderMetadataLifecycle(t *testing.T) {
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
		`INSERT INTO items(id,name,title) VALUES (3,'unrelated','Manual item')`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
		`INSERT INTO items_match(item_id,folder,files_inside) VALUES (1,'existing',99),(2,'existing',99),(1,'parent/nested',77),(1,'offline',55)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rootA, rootB := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	writeFile := func(root, name string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("content"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []struct{ root, name string }{{rootA, "existing/a.txt"}, {rootB, "existing/b.mp4"}, {rootA, "parent/nested/c.jpg"}, {rootA, "incoming/one.txt"}} {
		writeFile(file.root, file.name)
	}
	older := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	newer := older.Add(time.Hour)
	setTime := func(root, folder string, value time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(root, folder), value, value); err != nil {
			t.Fatal(err)
		}
	}
	setTime(rootA, "existing", older)
	setTime(rootB, "existing", newer)
	setTime(rootA, "incoming", older)
	setTime(rootA, "parent/nested", older)
	token := registerAndLogin(t, srv)
	request := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		payload := ""
		if value, ok := body.(string); ok {
			payload = value
		} else if body != nil {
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
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body.String())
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
	settings := func(roots ...string) {
		request("PUT", "/api/settings/items-match", map[string]any{"paths": roots}, 200)
	}
	find := func(itemID int, folder string) map[string]any {
		t.Helper()
		page := request("GET", "/api/items-match", nil, 200)
		for _, raw := range page["list"].([]any) {
			record := raw.(map[string]any)
			if record["itemId"] == float64(itemID) && record["folder"] == folder {
				return record
			}
		}
		t.Fatalf("record missing: %d %s", itemID, folder)
		return nil
	}
	assertMetadata := func(record map[string]any, count, modifiedAt any) {
		t.Helper()
		if record["filesInside"] != count || record["modifiedAt"] != modifiedAt {
			t.Fatalf("unexpected metadata: %#v want %v/%v", record, count, modifiedAt)
		}
	}
	edit := func(record map[string]any, itemID int, folder string, status int) map[string]any {
		return request("PUT", "/api/items-match/"+fmtInt(int(record["id"].(float64))), map[string]any{"itemId": itemID, "folder": folder, "original": map[string]any{"itemId": record["itemId"], "folder": record["folder"]}}, status)
	}
	settings(rootA, rootB)
	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, httptest.NewRequest("POST", "/api/items-match/folder-stats", strings.NewReader(`{"folder":"existing"}`)))
	if w.Code != 401 {
		t.Fatal("metadata preview must require authentication")
	}
	request("POST", "/api/items-match/folder-stats", `{"folder":"../outside"}`, 400)
	request("POST", "/api/items-match/folder-stats", `{"folder":42}`, 400)
	preview := request("POST", "/api/items-match/folder-stats", `{"folder":"existing"}`, 200)
	assertMetadata(preview, float64(2), newer.Format(time.RFC3339Nano))
	assertMetadata(find(1, "existing"), float64(99), nil) // Preview and list reads never write statistics.
	offline := request("POST", "/api/items-match/folder-stats", `{"folder":"offline"}`, 200)
	assertMetadata(offline, nil, nil)
	if len(offline["warnings"].([]any)) == 0 {
		t.Fatal("offline preview needs a warning")
	}
	scan := request("POST", "/api/items-match/scan", nil, 200)
	if len(scan["warnings"].([]any)) != 0 {
		t.Fatal("scan must not probe unavailable historical folders")
	}
	assertMetadata(find(1, "existing"), float64(2), newer.Format(time.RFC3339Nano))
	assertMetadata(find(2, "existing"), float64(2), newer.Format(time.RFC3339Nano))
	assertMetadata(find(1, "parent/nested"), float64(1), older.Format(time.RFC3339Nano))
	assertMetadata(find(1, "offline"), float64(55), nil)
	found := false
	for _, raw := range scan["folders"].([]any) {
		folder := raw.(map[string]any)
		if folder["folder"] == "incoming" {
			assertMetadata(folder, float64(1), older.Format(time.RFC3339Nano))
			found = true
		}
		if folder["folder"] == "existing" {
			t.Fatal("existing folder became a new candidate")
		}
	}
	if !found {
		t.Fatal("new candidate missing")
	}
	var count int64
	if err := srv.DB.Table("items_match").Where("folder='incoming'").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("scan imported a candidate")
	}
	writeFile(rootA, "incoming/two.jpg")
	importTime := newer.Add(time.Hour)
	setTime(rootA, "incoming", importTime)
	request("POST", "/api/items-match/import", `{"matches":[{"folder":"incoming","itemId":3,"manual":true,"filesInside":1000,"modifiedAt":"fake"}]}`, 200)
	assertMetadata(find(3, "incoming"), float64(2), importTime.Format(time.RFC3339Nano))
	writeFile(rootA, "existing/new.txt")
	editTime := newer.Add(2 * time.Hour)
	setTime(rootA, "existing", editTime)
	record := edit(find(1, "existing"), 3, "existing", 200)
	assertMetadata(record, float64(3), editTime.Format(time.RFC3339Nano))
	writeFile(rootA, "existing/four.txt")
	setTime(rootA, "existing", editTime.Add(time.Hour))
	edit(record, 2, "existing", 409) // Conflict must not commit freshly collected metadata.
	assertMetadata(find(3, "existing"), float64(3), editTime.Format(time.RFC3339Nano))
	settings(filepath.Join(tmp, "unavailable"))
	record = edit(record, 1, "existing", 200)
	assertMetadata(record, float64(3), editTime.Format(time.RFC3339Nano))
	stale := record
	record = edit(record, 1, "new-offline", 200)
	assertMetadata(record, nil, nil)
	edit(stale, 3, "incoming", 409)
	assertMetadata(find(1, "new-offline"), nil, nil)
	settings(rootA, rootB)
	writeFile(rootA, "incoming/three.txt")
	archiveTime := editTime.Add(2 * time.Hour)
	setTime(rootA, "incoming", archiveTime)
	request("PUT", "/api/items/1", `{"matchFolders":["incoming","new-offline"]}`, 200)
	assertMetadata(find(1, "incoming"), float64(3), archiveTime.Format(time.RFC3339Nano))
	assertMetadata(find(1, "new-offline"), nil, nil)
	created := request("POST", "/api/items", `{"name":"metadata-create","matchFolders":["incoming"]}`, 200)
	assertMetadata(find(int(created["id"].(float64)), "incoming"), float64(3), archiveTime.Format(time.RFC3339Nano))
}
