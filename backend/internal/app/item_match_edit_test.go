package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsdb-go/backend/internal/repository"
)

func TestItemMatchFolderEditingAndVideoRefresh(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "resources"))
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
	request := func(method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s %s: status=%d want=%d body=%s", method, path, body, w.Code, status, w.Body.String())
		}
		var resp struct {
			Data map[string]any `json:"data"`
		}
		if status == http.StatusOK && method != http.MethodDelete {
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
		}
		return resp.Data
	}
	assertFolders := func(data map[string]any, folders []string, videoCount int) {
		t.Helper()
		raw, ok := data["matchFolders"].([]any)
		if !ok {
			t.Fatalf("matchFolders must be an array: %#v", data["matchFolders"])
		}
		got := []string{}
		for _, folder := range raw {
			got = append(got, folder.(string))
		}
		if !reflect.DeepEqual(got, folders) || data["isMatched"] != (len(folders) > 0) {
			t.Fatalf("folders=%v isMatched=%v want=%v", got, data["isMatched"], folders)
		}
		if videos, ok := data["videoList"].([]any); !ok || len(videos) != videoCount {
			t.Fatalf("videoList=%#v want count=%d", data["videoList"], videoCount)
		}
	}
	assertFolders(request(http.MethodGet, "/api/items/1?noTrack=1", "", 200), []string{}, 0)
	if srv.DB.Migrator().HasTable("items_match") {
		t.Fatal("match table must stay optional until the first nonempty save")
	}
	assertFolders(request(http.MethodPut, "/api/items/1", `{"matchFolders":[]}`, 200), []string{}, 0)
	if srv.DB.Migrator().HasTable("items_match") {
		t.Fatal("empty save must not create a match table")
	}
	roots := filepath.Join(tmp, "videos")
	for _, name := range []string{"folder-a/one.MP4", "folder-b/sub/two.webm"} {
		path := filepath.Join(roots, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rootJSON, _ := json.Marshal([]string{roots})
	if err := repository.NewSettingRepository(srv.DB).Set("items_match_list", string(rootJSON)); err != nil {
		t.Fatal(err)
	}
	assertFolders(request(http.MethodPut, "/api/items/1", `{"matchFolders":[" folder-a ","folder-a","nested\\child","offline"]}`, 200), []string{"folder-a", "nested/child", "offline"}, 1)
	var newCount int64
	if err := srv.DB.Raw(`SELECT count(*) FROM items_match WHERE item_id=1 AND ((folder='folder-a' AND files_inside=1 AND folder_modified_at IS NOT NULL) OR (folder IN ('nested/child','offline') AND files_inside IS NULL AND folder_modified_at IS NULL))`).Scan(&newCount).Error; err != nil || newCount != 3 {
		t.Fatalf("new records must store disk statistics or unknown values: count=%d err=%v", newCount, err)
	}
	if !srv.DB.Migrator().HasIndex("items_match", "idx_items_match_item_id") || srv.DB.Migrator().HasColumn("items_match", "is_primary") {
		t.Fatal("unexpected new match table schema")
	}
	for _, statement := range []string{
		`UPDATE items_match SET files_inside=5 WHERE item_id=1 AND folder='folder-a'`,
		`INSERT INTO items_match(item_id,folder,files_inside) VALUES (1,'folder-a',7),(1,' folder-b/ ',9),(2,'unrelated',11)`,
	} {
		if err := srv.DB.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	assertFolders(request(http.MethodPut, "/api/items/1", `{"matchFolders":["folder-b","folder-a"]}`, 200), []string{"folder-a", "folder-b"}, 2)
	assertCounts := func() {
		t.Helper()
		var values []int
		if err := srv.DB.Raw("SELECT files_inside FROM items_match WHERE item_id=1 AND folder='folder-a' ORDER BY files_inside").Scan(&values).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(values, []int{1, 1}) {
			t.Fatalf("retained duplicate associations must refresh their statistics: %v", values)
		}
		var count int64
		if err := srv.DB.Raw(`SELECT count(*) FROM items_match WHERE item_id=2 AND folder='unrelated' AND files_inside=11`).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("another item's match changed: count=%d err=%v", count, err)
		}
		if err := srv.DB.Raw(`SELECT count(*) FROM items_match WHERE item_id=1 AND folder='folder-b' AND files_inside=1 AND folder_modified_at IS NOT NULL`).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("normalized associations must refresh metadata: count=%d err=%v", count, err)
		}
	}
	assertCounts()
	assertFolders(request(http.MethodPut, "/api/items/1", `{"title":"Changed"}`, 200), []string{"folder-a", "folder-b"}, 2)
	page := request(http.MethodGet, "/api/items?matched=true&noTrack=1", "", 200)
	if page["total"] != float64(2) {
		t.Fatalf("matched filter did not refresh: %#v", page)
	}
	for _, body := range []string{
		`{"matchFolders":null}`, `{"matchFolders":"folder"}`, `{"matchFolders":[1]}`,
		`{"matchFolders":[null]}`, `{"matchFolders":[""]}`, `{"matchFolders":["   "]}`,
		`{"matchFolders":["."]}`, `{"matchFolders":["../outside"]}`, `{"matchFolders":["folder/../outside"]}`,
		`{"matchFolders":["/absolute"]}`, `{"matchFolders":["C:\\absolute"]}`, `{"matchFolders":["\\\\server\\share"]}`,
		`{"title":"Must not persist","matchFolders":["folder","../outside"]}`,
	} {
		request(http.MethodPut, "/api/items/1", body, 400)
	}
	data := request(http.MethodGet, "/api/items/1?noTrack=1", "", 200)
	assertFolders(data, []string{"folder-a", "folder-b"}, 2)
	if data["title"] != "Changed" {
		t.Fatal("invalid payload changed the item")
	}
	if err := srv.DB.Exec(`CREATE TRIGGER reject_match BEFORE INSERT ON items_match WHEN NEW.folder='blocked' BEGIN SELECT RAISE(ABORT,'blocked match'); END`).Error; err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/api/items/1", `{"title":"Must roll back","reference_id":2,"matchFolders":["blocked"]}`, 500)
	data = request(http.MethodGet, "/api/items/1?noTrack=1", "", 200)
	assertFolders(data, []string{"folder-a", "folder-b"}, 2)
	if data["title"] != "Changed" || data["reference_id"] != nil {
		t.Fatalf("item/reference rollback failed: %#v", data)
	}
	assertCounts()
	request(http.MethodPost, "/api/items", `{"name":"failed-create","reference_id":2,"matchFolders":["blocked"]}`, 500)
	var count int64
	if err := srv.DB.Raw(`SELECT count(*) FROM items WHERE name='failed-create'`).Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("failed create retained item: count=%d err=%v", count, err)
	}
	assertFolders(request(http.MethodPost, "/api/items", `{"name":"new-offline","matchFolders":["offline"]}`, 200), []string{"offline"}, 0)
	assertFolders(request(http.MethodPut, "/api/items/1", `{"matchFolders":[]}`, 200), []string{}, 0)
	page = request(http.MethodGet, "/api/items?matched=true&noTrack=1", "", 200)
	if page["total"] != float64(2) { // item 2 plus the new offline item
		t.Fatalf("clear did not update matched filter: %#v", page)
	}
	assertFolders(request(http.MethodPut, "/api/items/1", `{"matchFolders":["folder-a"]}`, 200), []string{"folder-a"}, 1)
	request(http.MethodDelete, "/api/items/1", "", 200)
	if err := srv.DB.Raw(`SELECT count(*) FROM items_match WHERE item_id=1`).Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("delete retained item matches: count=%d err=%v", count, err)
	}
	if _, err := os.Stat(filepath.Join(roots, "folder-a", "one.MP4")); err != nil {
		t.Fatal("association deletion must preserve the matched files")
	}
	assertFolders(request(http.MethodGet, "/api/items/2?noTrack=1", "", 200), []string{"unrelated"}, 0)
}

func TestItemMatchTableCreationRollsBackWithItem(t *testing.T) {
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
	if err := srv.DB.Exec(`CREATE INDEX idx_items_match_item_id ON items(title)`).Error; err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/items/1", strings.NewReader(`{"title":"Must roll back","matchFolders":["folder"]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, req)
	if w.Code != 500 || srv.DB.Migrator().HasTable("items_match") {
		t.Fatalf("table creation failed to roll back: status=%d body=%s", w.Code, w.Body.String())
	}
	var title string
	if err := srv.DB.Raw("SELECT title FROM items WHERE id=1").Scan(&title).Error; err != nil || title != "Sky" {
		t.Fatalf("item rollback failed: title=%s err=%v", title, err)
	}
}
