package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestItemsPrimaryFilterAndComputedFlag(t *testing.T) {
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
	request := func(method, path string, body ...string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(strings.Join(body, "")))
		req.Header.Set("Authorization", "Bearer "+token)
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		var resp struct {
			Success bool `json:"success"`
			Data    any  `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || !resp.Success {
			t.Fatalf("%s %s: status=%d body=%s", method, path, w.Code, w.Body.String())
		}
		data, _ := resp.Data.(map[string]any)
		return data
	}
	primaryIDs := map[int64]int64{}
	assertPrimary := func(item map[string]any) {
		t.Helper()
		id := int64(item["id"].(float64))
		wantFlag, wantID := float64(1), id
		if referenceID, ok := primaryIDs[id]; ok {
			wantFlag, wantID = 0, referenceID
		}
		if item["isPrimary"] != wantFlag || item["primaryId"] != float64(wantID) {
			t.Fatalf("item %d: isPrimary=%#v primaryId=%#v, want numeric %v/%d", id, item["isPrimary"], item["primaryId"], wantFlag, wantID)
		}
	}
	assertList := func(path string, wantPrimary bool, wantIDs []int64, wantTotal, wantPages int) {
		t.Helper()
		data := request(http.MethodGet, path)
		if data["primary"] != wantPrimary || data["total"] != float64(wantTotal) || data["pages"] != float64(wantPages) {
			t.Fatalf("%s: primary/total/pages=%v/%v/%v", path, data["primary"], data["total"], data["pages"])
		}
		var gotIDs []int64
		list, _ := data["list"].([]any)
		for _, raw := range list {
			item := raw.(map[string]any)
			id := int64(item["id"].(float64))
			gotIDs = append(gotIDs, id)
			assertPrimary(item)
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("%s: ids=%v, want %v", path, gotIDs, wantIDs)
		}
	}

	// An empty reference table makes every item primary.
	assertList("/api/items?noTrack=1", true, []int64{2, 1}, 2, 1)
	for _, stmt := range []string{
		`INSERT INTO items(id,base,category,name,title,content,tag,tag2,tag3)
		 VALUES (3,'wallpaper','hd','third','Third','','','',''),(4,'wallpaper','hd','fourth','Fourth','','','','')`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES (1,2),(3,2)`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT)`,
		`INSERT INTO items_match VALUES (1,'one'),(2,'two'),(4,'four'),(4,'another folder')`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	primaryIDs[1], primaryIDs[3] = 2, 2
	assertList("/api/items?noTrack=1", true, []int64{4, 2}, 2, 1)
	assertList("/api/items?noTrack=1&primary=true", true, []int64{4, 2}, 2, 1)
	assertList("/api/items?noTrack=1&primary=false", false, []int64{4, 3, 2, 1}, 4, 1)
	assertList("/api/items?noTrack=1&primary=0", false, []int64{4, 3, 2, 1}, 4, 1)
	assertList("/api/items?noTrack=1&sort=idAsc&pageSize=1", true, []int64{2}, 2, 2)
	assertList("/api/items?noTrack=1&sort=idAsc&pageSize=1&page=2", true, []int64{4}, 2, 2)
	assertList("/api/items?noTrack=1&primary=false&sort=idAsc&pageSize=1&page=2", false, []int64{2}, 4, 4)
	assertList("/api/items?noTrack=1&matched=true", true, []int64{4, 2}, 2, 1)
	assertList("/api/items?noTrack=1&primary=false&matched=true", false, []int64{4, 2, 1}, 3, 1)
	assertList("/api/items?noTrack=1&matchMode=or&category=hd&keyword=sky", true, []int64{4}, 1, 1)
	assertList("/api/items?noTrack=1&primary=false&matchMode=or&category=hd&keyword=sky", false, []int64{4, 3, 1}, 3, 1)
	for _, id := range []string{"1", "2", "3", "4"} {
		assertPrimary(request(http.MethodGet, "/api/items/"+id+"?noTrack=1"))
	}
	assertPrimary(request(http.MethodPut, "/api/items/1?noTrack=1", `{"title":"Updated secondary"}`))
	created := request(http.MethodPost, "/api/items?noTrack=1", `{"name":"created-primary"}`)
	assertPrimary(created)
	request(http.MethodDelete, "/api/items/5?noTrack=1")
	for _, id := range []string{"1", "2", "4"} {
		request(http.MethodPost, "/api/items/"+id+"/favorite")
	}
	assertList("/api/favorites?noTrack=1&matched=true", true, []int64{4, 2}, 2, 1)
	assertList("/api/items?noTrack=1&primary=false&favi=true&matched=true", false, []int64{4, 2, 1}, 3, 1)

	// Deleting a secondary item preserves the primary flag of its reference.
	request(http.MethodDelete, "/api/items/1?noTrack=1")
	delete(primaryIDs, 1)
	assertPrimary(request(http.MethodGet, "/api/items/2?noTrack=1"))
	assertPrimary(request(http.MethodGet, "/api/items/3?noTrack=1"))
	request(http.MethodDelete, "/api/items/3?noTrack=1")
	delete(primaryIDs, 3)
	assertList("/api/items?noTrack=1", true, []int64{4, 2}, 2, 1)
}
