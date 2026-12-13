package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestMatchFamilyAPIRefreshesStatisticsAndDetailVideos(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := srv.DB.DB()
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { raw.Close() })
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO items(id,name) VALUES(3,'grandchild'),(4,'sibling'),(5,'target')`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES(2,1),(3,2),(4,1)`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,folder_modified_at TEXT)`,
		`INSERT INTO items_match VALUES(1,'old',1,'2020-01-01T00:00:00Z'),(2,'old',2,'2020-01-01T00:00:00Z'),
		 (2,'extra',3,'2020-01-01T00:00:00Z'),(3,'old',4,'2020-01-01T00:00:00Z'),
		 (4,'sibling-only',5,'2020-01-01T00:00:00Z'),(5,'target',20,'2020-05-01T00:00:00Z')`,
	} {
		if err := srv.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(tmp, "videos")
	for _, folder := range []string{"new", "extra"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "new", name), []byte("content"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("clip.mp4")
	writeFile("notes.txt")
	token := registerAndLogin(t, srv)
	request := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		payload := []byte{}
		if body != nil {
			var err error
			payload, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(payload)))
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
	request("PUT", "/api/settings/items-match", map[string]any{"paths": []string{root}}, 200)
	find := func(itemID int, folder string) map[string]any {
		t.Helper()
		page := request("GET", "/api/items-match", nil, 200)
		for _, raw := range page["list"].([]any) {
			record := raw.(map[string]any)
			if record["itemId"] == float64(itemID) && record["folder"] == folder {
				return record
			}
		}
		t.Fatalf("item %d folder %q missing", itemID, folder)
		return nil
	}
	assertDetails := func(ids []int, folders []string, videoCount int) {
		t.Helper()
		for _, id := range ids {
			data := request("GET", fmt.Sprintf("/api/items/%d?noTrack=1", id), nil, 200)
			got := []string{}
			for _, folder := range data["matchFolders"].([]any) {
				got = append(got, folder.(string))
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, folders) {
				t.Fatalf("item %d folders=%v want=%v", id, got, folders)
			}
			if videos := data["videoList"].([]any); len(videos) != videoCount {
				t.Fatalf("item %d videos=%v", id, videos)
			}
		}
	}
	record := find(2, "old")
	updated := request("PUT", fmt.Sprintf("/api/items-match/%.0f", record["id"]), map[string]any{
		"itemId": 2, "folder": "new", "original": map[string]any{"itemId": 2, "folder": "old"},
	}, 200)
	if updated["id"] != record["id"] || updated["filesInside"] != float64(2) || updated["modifiedAt"] == nil {
		t.Fatalf("invalid edit metadata: %v", updated)
	}
	assertDetails([]int{1, 2, 3, 4}, []string{"extra", "new"}, 1)
	for _, id := range []int{1, 2, 3, 4} {
		other := find(id, "new")
		if other["filesInside"] != updated["filesInside"] || other["modifiedAt"] != updated["modifiedAt"] {
			t.Fatalf("item %d statistics differ: %v", id, other)
		}
	}
	writeFile("second.mp4")
	request("POST", "/api/items-match/scan", nil, 200)
	for _, id := range []int{1, 2, 3, 4} {
		if other := find(id, "new"); other["filesInside"] != float64(3) {
			t.Fatalf("scan missed item %d: %v", id, other)
		}
	}
	assertDetails([]int{1, 2, 3, 4}, []string{"extra", "new"}, 2)
	grandchild := find(3, "new")
	deleted := request("DELETE", fmt.Sprintf("/api/items-match/%.0f", grandchild["id"]), map[string]any{"original": map[string]any{"itemId": 3, "folder": "new"}}, 200)
	if deleted["deleted"] != float64(1) {
		t.Fatalf("delete count includes family copies: %v", deleted)
	}
	assertDetails([]int{1, 2, 3, 4}, []string{"extra"}, 0)
	request("POST", "/api/items-reference", map[string]any{"item_id": 1, "reference_id": 3}, 400)
	request("PUT", "/api/items-reference/2", map[string]any{"reference_id": 5, "original_reference_id": 1}, 200)
	assertDetails([]int{2, 3, 5}, []string{"target"}, 0)
	assertDetails([]int{1, 4}, []string{"extra"}, 0)
	request("DELETE", "/api/items-reference/2", map[string]any{"original_reference_id": 5}, 200)
	assertDetails([]int{2, 3}, []string{"target"}, 0)
	for _, sql := range []string{"PRAGMA foreign_keys=OFF", "UPDATE items_reference SET reference_id=999 WHERE item_id=3", "PRAGMA foreign_keys=ON"} {
		if err := srv.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	broken := find(3, "target")
	request("DELETE", fmt.Sprintf("/api/items-match/%.0f", broken["id"]), map[string]any{"original": map[string]any{"itemId": 3, "folder": "target"}}, 409)
	request("DELETE", "/api/items-reference/3", map[string]any{"original_reference_id": 999}, 200)
	assertDetails([]int{3}, []string{"target"}, 0)
}
