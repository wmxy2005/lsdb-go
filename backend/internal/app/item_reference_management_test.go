package app

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestReferenceManagementAPI(t *testing.T) {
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
	if err := srv.DB.Exec(`INSERT INTO items(id,name,title) VALUES
		(3,'secondary-three','Third source'),(4,'primary-four','Fourth target'),
		(5,'literal%_name','Fifth target'),(6,'sixth','Sixth source')`).Error; err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE items SET subcategory='source-sub',thumbnail='source-cover.jpg',tag=' first ;second; first ;; third ',tag2='excluded',tag3='also excluded' WHERE id=1`,
		`UPDATE items SET subcategory='primary-sub',thumbnail='primary-cover.png',tag='target one;target two' WHERE id=2`,
		`UPDATE items SET tag=' ; ; ' WHERE id=3`,
		`UPDATE items SET tag='single' WHERE id=4`,
	} {
		if err := srv.DB.Exec(statement).Error; err != nil {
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
	assertReference := func(itemID, referenceID int64) {
		t.Helper()
		var found int64
		if err := srv.DB.Table("items_reference").Where("item_id=? AND reference_id=?", itemID, referenceID).Count(&found).Error; err != nil || found != 1 {
			t.Fatalf("reference %d -> %d not preserved: count=%d err=%v", itemID, referenceID, found, err)
		}
	}
	for _, endpoint := range []struct{ method, path string }{
		{"GET", "/api/items-reference"}, {"POST", "/api/items-reference"},
		{"PUT", "/api/items-reference/1"}, {"DELETE", "/api/items-reference/1"},
	} {
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, httptest.NewRequest(endpoint.method, endpoint.path, nil))
		if w.Code != 401 {
			t.Fatalf("%s must require auth: %d", endpoint.path, w.Code)
		}
	}
	initial := request("GET", "/api/items-reference", "", 200)
	if initial["total"] != float64(0) || len(initial["list"].([]any)) != 0 || initial["pageSize"] != float64(20) {
		t.Fatalf("unexpected empty page: %#v", initial)
	}
	created := request("POST", "/api/items-reference", `{"item_id":1,"reference_id":2}`, 200)
	if created["item_id"] != float64(1) || created["reference_id"] != float64(2) || created["item"] == nil || created["reference_item"] == nil {
		t.Fatalf("incomplete record: %#v", created)
	}
	assertSummary := func(raw any, subcategory string, thumbnail any, tags ...string) {
		t.Helper()
		summary := raw.(map[string]any)
		value, exists := summary["thumbnail"]
		if summary["subcategory"] != subcategory || !exists || value != thumbnail {
			t.Fatalf("unexpected item summary: %#v, want subcategory=%q thumbnail=%#v", summary, subcategory, thumbnail)
		}
		gotTags, ok := summary["tags"].([]any)
		if !ok || len(gotTags) != len(tags) {
			t.Fatalf("unexpected summary tags: %#v, want %v", summary["tags"], tags)
		}
		for i, tag := range tags {
			if gotTags[i] != tag {
				t.Fatalf("unexpected summary tags: %#v, want %v", gotTags, tags)
			}
		}
		if _, exists := summary["Tag"]; exists {
			t.Fatalf("raw tags must not appear in the response: %#v", summary)
		}
	}
	assertSummary(created["item"], "source-sub", "source-cover.jpg", "first", "second", "third")
	assertSummary(created["reference_item"], "primary-sub", "primary-cover.png", "target one", "target two")
	withoutCover := request("POST", "/api/items-reference", `{"item_id":3,"reference_id":2}`, 200)
	assertSummary(withoutCover["item"], "", nil)
	assertSummary(withoutCover["reference_item"], "primary-sub", "primary-cover.png", "target one", "target two")
	request("POST", "/api/items-reference", `{"item_id":2,"reference_id":4}`, 200)
	request("POST", "/api/items-reference", `{"item_id":1,"reference_id":4}`, 409)
	request("POST", "/api/items-reference", `{"item_id":1,"reference_id":2}`, 409)
	assertReference(1, 2)
	item := request("GET", "/api/items/1?noTrack=1", "", 200)
	if item["isPrimary"] != float64(0) || item["primaryId"] != float64(2) || item["reference_id"] != float64(2) {
		t.Fatalf("direct reference was resolved recursively: %#v", item)
	}
	page := request("GET", "/api/items-reference?page=2&pageSize=1", "", 200)
	if page["total"] != float64(3) || page["list"].([]any)[0].(map[string]any)["item_id"] != float64(2) {
		t.Fatalf("wrong ordering/pagination: %#v", page)
	}
	listed := page["list"].([]any)[0].(map[string]any)
	assertSummary(listed["item"], "primary-sub", "primary-cover.png", "target one", "target two")
	assertSummary(listed["reference_item"], "", nil, "single")
	firstRecord := request("GET", "/api/items-reference?keyword=1&pageSize=1", "", 200)
	firstSummary := firstRecord["list"].([]any)[0].(map[string]any)
	assertSummary(firstSummary["item"], "source-sub", "source-cover.jpg", "first", "second", "third")
	assertSummary(firstSummary["reference_item"], "primary-sub", "primary-cover.png", "target one", "target two")
	for _, path := range []string{"/api/items-reference?keyword=Third", "/api/items-reference?keyword=secondary-three", "/api/items-reference?keyword=Fourth", "/api/items-reference?keyword=4"} {
		data := request("GET", path, "", 200)
		if data["total"] != float64(1) {
			t.Fatalf("both endpoints must be searchable: %s %#v", path, data)
		}
	}
	for _, body := range []string{`{}`, `{"item_id":0,"reference_id":2}`, `{"item_id":6,"reference_id":null}`, `{"item_id":6,"reference_id":1.5}`, `{"item_id":6,"reference_id":"2"}`, `{"item_id":6,"reference_id":6}`, `{"item_id":999,"reference_id":2}`, `{"item_id":6,"reference_id":999}`} {
		request("POST", "/api/items-reference", body, 400)
	}
	for _, path := range []string{"/api/items-reference?page=0", "/api/items-reference?page=bad", "/api/items-reference?pageSize=0", "/api/items-reference?pageSize=201", "/api/items-reference?page=9223372036854775807&pageSize=200"} {
		request("GET", path, "", 400)
	}
	request("PUT", "/api/items-reference/1", `{"reference_id":4}`, 400)
	request("DELETE", "/api/items-reference/1", `{}`, 400)
	request("PUT", "/api/items-reference/1", `{"reference_id":999,"original_reference_id":2}`, 400)
	request("PUT", "/api/items-reference/1", `{"reference_id":1,"original_reference_id":2}`, 400)
	assertReference(1, 2)
	updated := request("PUT", "/api/items-reference/1", `{"reference_id":4,"original_reference_id":2}`, 200)
	assertSummary(updated["item"], "source-sub", "source-cover.jpg", "first", "second", "third")
	assertSummary(updated["reference_item"], "", nil, "single")
	request("PUT", "/api/items-reference/1", `{"reference_id":5,"original_reference_id":2}`, 409)
	request("DELETE", "/api/items-reference/1", `{"original_reference_id":2}`, 409)
	assertReference(1, 4)
	request("PUT", "/api/items-reference/6", `{"reference_id":2,"original_reference_id":2}`, 404)
	request("DELETE", "/api/items-reference/6", `{"original_reference_id":2}`, 404)
	request("DELETE", "/api/items-reference/1", `{"original_reference_id":4}`, 200)
	item = request("GET", "/api/items/1?noTrack=1", "", 200)
	if item["isPrimary"] != float64(1) || item["primaryId"] != float64(1) || item["reference_id"] != nil {
		t.Fatalf("deletion did not restore primary status: %#v", item)
	}
	assertReference(3, 2)
	request("PUT", "/api/items/3", `{"reference_id":5}`, 200)
	request("PUT", "/api/items-reference/3", `{"reference_id":4,"original_reference_id":2}`, 409)
	request("DELETE", "/api/items-reference/3", `{"original_reference_id":2}`, 409)
	literal := request("GET", "/api/items-reference?keyword=%25_", "", 200)
	if literal["total"] != float64(1) {
		t.Fatalf("LIKE wildcard characters must be literal: %#v", literal)
	}
	assertReference(3, 5)

	t.Run("transaction failures preserve records", func(t *testing.T) {
		for _, mutation := range []struct{ event, method, path, body string }{
			{"INSERT", "POST", "/api/items-reference", `{"item_id":6,"reference_id":2}`},
			{"UPDATE", "PUT", "/api/items-reference/3", `{"reference_id":4,"original_reference_id":5}`},
			{"DELETE", "DELETE", "/api/items-reference/3", `{"original_reference_id":5}`},
		} {
			if err := srv.DB.Exec("CREATE TRIGGER reject_reference_management AFTER " + mutation.event + " ON items_reference BEGIN SELECT RAISE(ABORT,'blocked'); END").Error; err != nil {
				t.Fatal(err)
			}
			request(mutation.method, mutation.path, mutation.body, 500)
			assertReference(3, 5)
			var count int64
			if err := srv.DB.Table("items_reference").Where("item_id=6").Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("failed create persisted: %d %v", count, err)
			}
			if err := srv.DB.Exec("DROP TRIGGER reject_reference_management").Error; err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("legacy self and orphan references remain manageable", func(t *testing.T) {
		for _, statement := range []string{"PRAGMA foreign_keys=OFF", "INSERT INTO items_reference(item_id,reference_id) VALUES(5,5),(999,2),(6,998)", "PRAGMA foreign_keys=ON"} {
			if err := srv.DB.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
		}
		data := request("GET", "/api/items-reference?pageSize=50", "", 200)
		for _, raw := range data["list"].([]any) {
			record := raw.(map[string]any)
			if record["item_id"] == float64(999) && record["item"] != nil {
				t.Fatal("missing source must be null")
			}
			if record["item_id"] == float64(6) && record["reference_item"] != nil {
				t.Fatal("missing target must be null")
			}
		}
		request("DELETE", "/api/items-reference/999", `{"original_reference_id":2}`, 200)
		request("PUT", "/api/items-reference/6", `{"reference_id":4,"original_reference_id":998}`, 200)
		request("DELETE", "/api/items-reference/5", `{"original_reference_id":5}`, 200)
		assertReference(6, 4)
		var count int64
		if err := srv.DB.Table("items").Where("id IN (5,6)").Count(&count).Error; err != nil || count != 2 {
			t.Fatalf("deleting references removed items: %d %v", count, err)
		}
	})
}

func TestReferenceBatchDeletionIsAtomic(t *testing.T) {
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
	for _, statement := range []string{
		`INSERT INTO items(id,name) VALUES(3,'three'),(4,'four'),(5,'five'),(6,'six')`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES(1,2),(3,2),(4,5),(6,5)`,
	} {
		if err := srv.DB.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	token := registerAndLogin(t, srv)
	const endpoint = "/api/items-reference/batch-delete"
	request := func(body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("batch deletion: status=%d want=%d body=%s", w.Code, status, w.Body.String())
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
	assertReferences := func(expected map[int64]int64) {
		t.Helper()
		var rows []struct{ ItemID, ReferenceID int64 }
		if err := srv.DB.Table("items_reference").Select("item_id,reference_id").Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if len(rows) != len(expected) {
			t.Fatalf("unexpected references: %+v, want %v", rows, expected)
		}
		for _, row := range rows {
			if expected[row.ItemID] != row.ReferenceID {
				t.Fatalf("unexpected reference: %+v, want %v", row, expected)
			}
		}
	}
	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, httptest.NewRequest("POST", endpoint, nil))
	if w.Code != 401 {
		t.Fatalf("batch deletion must require auth: %d", w.Code)
	}
	initial := map[int64]int64{1: 2, 3: 2, 4: 5, 6: 5}
	for _, body := range []string{
		`{}`, `{"records":[]}`, `{"records":null}`, `{"records":"bad"}`, `{"records":[null]}`,
		`{"records":[{"item_id":1}]}`, `{"records":[{"item_id":0,"original_reference_id":2}]}`,
		`{"records":[{"item_id":1,"original_reference_id":-1}]}`,
		`{"records":[{"item_id":"1","original_reference_id":2}]}`,
		`{"records":[{"item_id":1,"original_reference_id":2.5}]}`,
		`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":1,"original_reference_id":2}]}`,
		`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":3}]}`,
	} {
		request(body, 400)
		assertReferences(initial)
	}
	request(`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":3,"original_reference_id":4}]}`, 409)
	assertReferences(initial)
	request(`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":999,"original_reference_id":2}]}`, 409)
	assertReferences(initial)
	if err := srv.DB.Exec(`CREATE TRIGGER reject_batch_delete AFTER DELETE ON items_reference
		WHEN OLD.item_id=3 BEGIN SELECT RAISE(ABORT,'blocked'); END`).Error; err != nil {
		t.Fatal(err)
	}
	request(`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":3,"original_reference_id":2}]}`, 500)
	assertReferences(initial)
	if err := srv.DB.Exec("DROP TRIGGER reject_batch_delete").Error; err != nil {
		t.Fatal(err)
	}
	result := request(`{"records":[{"item_id":1,"original_reference_id":2},{"item_id":3,"original_reference_id":2}]}`, 200)
	if result["deleted"] != float64(2) {
		t.Fatalf("wrong deletion count: %#v", result)
	}
	assertReferences(map[int64]int64{4: 5, 6: 5})
	var itemCount int64
	if err := srv.DB.Table("items").Count(&itemCount).Error; err != nil || itemCount != 6 {
		t.Fatalf("batch deletion removed items: count=%d err=%v", itemCount, err)
	}
	for _, statement := range []string{
		"PRAGMA foreign_keys=OFF",
		"INSERT INTO items_reference(item_id,reference_id) VALUES(5,5),(999,5)",
		"PRAGMA foreign_keys=ON",
	} {
		if err := srv.DB.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	result = request(`{"records":[{"item_id":5,"original_reference_id":5},{"item_id":999,"original_reference_id":5}]}`, 200)
	if result["deleted"] != float64(2) {
		t.Fatalf("legacy references not deleted: %#v", result)
	}
	assertReferences(map[int64]int64{4: 5, 6: 5})
}
