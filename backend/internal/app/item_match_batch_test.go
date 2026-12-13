package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchBatchDeletionIsAtomic(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "test.db"))
	t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
	t.Setenv("LSDB_JWT_SECRET", "test-secret")
	srv, err := New()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := srv.DB.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := seedData(srv.DB); err != nil {
		t.Fatal(err)
	}
	token := registerAndLogin(t, srv)
	const endpoint = "/api/items-match/batch-delete"
	request := func(body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body.String())
		}
		var result struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Success != (status == 200) {
			t.Fatalf("unexpected success flag: %s", w.Body.String())
		}
		return result.Data
	}
	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, httptest.NewRequest("POST", endpoint, nil))
	if w.Code != 401 {
		t.Fatalf("bulk deletion must require auth: %d", w.Code)
	}
	request(`{"records":[{"id":1,"original":{"itemId":1,"folder":"one"}}]}`, 409)
	for _, statement := range []string{
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
		`INSERT INTO items_match(rowid,item_id,folder,files_inside) VALUES
		 (1,1,'one',7),(2,2,'two',8),(3,NULL,NULL,9),(4,999,'orphan',10),(5,1,'',11),(6,NULL,'legacy',12)`,
	} {
		if err := srv.DB.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() string {
		t.Helper()
		var rows []map[string]any
		if err := srv.DB.Table("items_match").Select("rowid AS id,item_id,folder,files_inside").Order("rowid").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	initial := snapshot()
	assertUnchanged := func() {
		t.Helper()
		if got := snapshot(); got != initial {
			t.Fatalf("failed deletion changed records: %s want %s", got, initial)
		}
	}
	for _, body := range []string{
		`{}`, `{"records":[]}`, `{"records":null}`, `{"records":"bad"}`, `{"records":[null]}`,
		`{"records":[{"id":1}]}`, `{"records":[{"id":1,"original":null}]}`,
		`{"records":[{"id":1,"original":{}}]}`, `{"records":[{"id":1,"original":{"itemId":1}}]}`,
		`{"records":[{"id":1,"original":{"folder":"one"}}]}`,
		`{"records":[{"id":0,"original":{"itemId":1,"folder":"one"}}]}`,
		`{"records":[{"id":-1,"original":{"itemId":1,"folder":"one"}}]}`,
		`{"records":[{"id":"1","original":{"itemId":1,"folder":"one"}}]}`,
		`{"records":[{"id":1.5,"original":{"itemId":1,"folder":"one"}}]}`,
		`{"records":[{"id":1,"original":{"itemId":"1","folder":"one"}}]}`,
		`{"records":[{"id":1,"original":{"itemId":1,"folder":42}}]}`,
		`{"records":[{"id":1,"original":{"itemId":1,"folder":"one"}},{"id":1,"original":{"itemId":1,"folder":"one"}}]}`,
	} {
		request(body, 400)
		assertUnchanged()
	}
	for _, second := range []string{
		`{"id":2,"original":{"itemId":1,"folder":"two"}}`,
		`{"id":2,"original":{"itemId":2,"folder":"two/"}}`,
		`{"id":999,"original":{"itemId":2,"folder":"two"}}`,
	} {
		request(`{"records":[{"id":1,"original":{"itemId":1,"folder":"one"}},`+second+`]}`, 409)
		assertUnchanged()
	}
	const pair = `{"records":[{"id":1,"original":{"itemId":1,"folder":"one"}},{"id":2,"original":{"itemId":2,"folder":"two"}}]}`
	if err := srv.DB.Exec(`CREATE TRIGGER reject_match_batch AFTER DELETE ON items_match
		WHEN OLD.rowid=2 BEGIN SELECT RAISE(ABORT,'blocked'); END`).Error; err != nil {
		t.Fatal(err)
	}
	request(pair, 500)
	assertUnchanged()
	if err := srv.DB.Exec("DROP TRIGGER reject_match_batch").Error; err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(tmp, "one")
	if err := os.MkdirAll(folder, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "keep.mp4")
	if err := os.WriteFile(file, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	configuredRoots, _ := json.Marshal([]string{tmp})
	if err := srv.DB.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", "items_match_list", string(configuredRoots)).Error; err != nil {
		t.Fatal(err)
	}
	if result := request(pair, 200); result["deleted"] != float64(2) {
		t.Fatalf("unexpected deletion count: %#v", result)
	}
	var remaining int64
	if err := srv.DB.Table("items_match").Count(&remaining).Error; err != nil || remaining != 4 {
		t.Fatalf("unexpected remaining records: %d %v", remaining, err)
	}
	var remainingFiles int64
	if err := srv.DB.Table("items_match").Select("SUM(files_inside)").Scan(&remainingFiles).Error; err != nil || remainingFiles != 42 {
		t.Fatalf("bulk deletion changed other file counts: %d %v", remainingFiles, err)
	}
	if result := request(`{"records":[{"id":3,"original":{"itemId":null,"folder":null}},{"id":4,"original":{"itemId":999,"folder":"orphan"}},{"id":5,"original":{"itemId":1,"folder":""}},{"id":6,"original":{"itemId":null,"folder":"legacy"}}]}`, 200); result["deleted"] != float64(4) {
		t.Fatalf("legacy records must remain manageable: %#v", result)
	}
	if err := srv.DB.Table("items_match").Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("legacy deletion left records: %d %v", remaining, err)
	}
	var itemCount int64
	if err := srv.DB.Table("items").Count(&itemCount).Error; err != nil || itemCount != 2 {
		t.Fatalf("bulk deletion removed items: %d %v", itemCount, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("bulk deletion changed files: %q %v", data, err)
	}
}
