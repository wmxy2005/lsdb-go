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

func TestItemsReferenceEditingIsAtomicAndUpdatesPrimaryFields(t *testing.T) {
	tmp := t.TempDir()
	files := filepath.Join(tmp, "files")
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", files)
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sqlDB, _ := srv.DB.DB(); sqlDB.Close() }()
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.Exec(`INSERT INTO items(id,name,title,content,tag,tag2,tag3) VALUES (3,'third','Third','','','','')`).Error; err != nil {
		t.Fatal(err)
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
			t.Fatalf("%s %s %s: status=%d, want %d, body=%s", method, path, body, w.Code, status, w.Body.String())
		}
		var response struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.Success != (status == http.StatusOK) {
			t.Fatalf("unexpected success flag: %s", w.Body.String())
		}
		if status == 400 && strings.Contains(body, `"referenceId"`) && !strings.Contains(w.Body.String(), "use reference_id") {
			t.Fatalf("old field was not explicitly rejected: %s", w.Body.String())
		}
		return response.Data
	}
	assertPrimary := func(data map[string]any, id, referenceID int64) {
		t.Helper()
		if _, exists := data["referenceId"]; exists {
			t.Fatalf("response retained legacy referenceId: %#v", data)
		}
		flag, primaryID := float64(1), id
		var reference any
		if referenceID > 0 {
			flag, primaryID, reference = 0, referenceID, float64(referenceID)
		}
		if data["id"] != float64(id) || data["isPrimary"] != flag || data["primaryId"] != float64(primaryID) {
			t.Fatalf("unexpected primary fields for item %d: %#v", id, data)
		}
		if got, exists := data["reference_id"]; !exists || got != reference {
			t.Fatalf("item %d reference_id=%#v exists=%v, want %#v", id, got, exists, reference)
		}
	}
	assertPrimary(request(http.MethodGet, "/api/items/1?noTrack=1", "", 200), 1, 0)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":2}`, 200), 1, 2)
	for _, body := range []string{`{"referenceId":2}`, `{"referenceId":null}`, `{"title":"Must not persist","referenceId":2}`, `{"reference_id":3,"referenceId":2}`} {
		request(http.MethodPut, "/api/items/1", body, 400)
		assertPrimary(request(http.MethodGet, "/api/items/1?noTrack=1", "", 200), 1, 2)
	}
	request(http.MethodPost, "/api/items", `{"name":"legacy-create","referenceId":2}`, 400)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"title":"Changed title"}`, 200), 1, 2)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":3}`, 200), 1, 3)
	assertPrimary(request(http.MethodPut, "/api/items/2", `{"reference_id":3}`, 200), 2, 3)
	// A reference to a secondary item stays direct rather than resolving a chain.
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":2}`, 200), 1, 2)
	request(http.MethodPut, "/api/items/1", `{"reference_id":1}`, 400)
	assertPrimary(request(http.MethodGet, "/api/items/1?noTrack=1", "", 200), 1, 2)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":null}`, 200), 1, 0)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":null}`, 200), 1, 0)
	assertPrimary(request(http.MethodPut, "/api/items/1", `{"reference_id":2}`, 200), 1, 2)

	page := request(http.MethodGet, "/api/items?primary=false&noTrack=1", "", 200)
	for _, raw := range page["list"].([]any) {
		item := raw.(map[string]any)
		id := int64(item["id"].(float64))
		if id == 3 {
			assertPrimary(item, id, 0)
		} else {
			assertPrimary(item, id, id+1)
		}
	}
	page = request(http.MethodGet, "/api/items?noTrack=1", "", 200)
	if page["total"] != float64(1) {
		t.Fatalf("setting a reference did not update the primary filter: %#v", page)
	}
	request(http.MethodPost, "/api/items", `{"name":"self-create","reference_id":4}`, 400)
	assertPrimary(request(http.MethodPost, "/api/items", `{"name":"new-secondary","reference_id":3}`, 200), 4, 3)
	assertPrimary(request(http.MethodPost, "/api/items", `{"name":"new-primary","reference_id":null}`, 200), 5, 0)
	assertPrimary(request(http.MethodPost, "/api/items", `{"name":"default-primary"}`, 200), 6, 0)
	request(http.MethodPost, "/api/items", `{"name":"must-roll-back","reference_id":999}`, 400)
	var count int64
	if err := srv.DB.Raw("SELECT COUNT(*) FROM items").Scan(&count).Error; err != nil || count != 6 {
		t.Fatalf("invalid creation left an item: count=%d err=%v", count, err)
	}

	oldFolder := filepath.Join(files, "wallpaper", "4k", "sky")
	if err := os.MkdirAll(oldFolder, 0755); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`1`, `999`, `0`, `-1`, `1.5`, `"2"`, `true`, `{}`, `9223372036854775808`} {
		request(http.MethodPut, "/api/items/1", `{"name":"must-not-rename","title":"Must not persist","reference_id":`+value+`}`, 400)
		item := request(http.MethodGet, "/api/items/1?noTrack=1", "", 200)
		assertPrimary(item, 1, 2)
		if item["title"] != "Changed title" || item["name"] != "sky" {
			t.Fatalf("invalid reference persisted metadata: %#v", item)
		}
	}
	if _, err := os.Stat(oldFolder); err != nil {
		t.Fatalf("invalid reference renamed the original folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(files, "wallpaper", "4k", "must-not-rename")); !os.IsNotExist(err) {
		t.Fatalf("invalid reference created the target folder: %v", err)
	}
	// A failure while writing the association must also roll back metadata.
	if err := srv.DB.Exec(`CREATE TRIGGER reject_reference BEFORE UPDATE ON items_reference
		BEGIN SELECT RAISE(ABORT, 'forced reference failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/api/items/1", `{"title":"Must roll back","reference_id":3}`, 500)
	item := request(http.MethodGet, "/api/items/1?noTrack=1", "", 200)
	assertPrimary(item, 1, 2)
	if item["title"] != "Changed title" {
		t.Fatalf("failed association write persisted metadata: %#v", item)
	}
	if err := srv.DB.Exec("DROP TRIGGER reject_reference").Error; err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/api/items/1", `{}`, 400)
	// Legacy self-links can still be inspected and removed, or left untouched.
	if err := srv.DB.Exec(`INSERT INTO items_reference(item_id,reference_id) VALUES (3,3)`).Error; err != nil {
		t.Fatal(err)
	}
	assertPrimary(request(http.MethodGet, "/api/items/3?noTrack=1", "", 200), 3, 3)
	assertPrimary(request(http.MethodPut, "/api/items/3", `{"title":"Legacy self-reference"}`, 200), 3, 3)
	assertPrimary(request(http.MethodPut, "/api/items/3", `{"reference_id":null}`, 200), 3, 0)
}
