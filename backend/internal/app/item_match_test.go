package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
)

func TestItemsReturnLocalFolderMatchFlag(t *testing.T) {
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
	request := func(method, path string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: status=%d body=%s", method, path, w.Code, w.Body.String())
		}
		var resp struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	assertMatched := func(item map[string]any, want bool) {
		t.Helper()
		got, ok := item["isMatched"].(bool)
		if !ok || got != want {
			t.Fatalf("item %v isMatched=%#v, want boolean %v", item["id"], item["isMatched"], want)
		}
	}
	assertPage := func(path string, wantID float64, wantMatched bool) map[string]any {
		t.Helper()
		data := request(http.MethodGet, path)
		items := data["list"].([]any)
		if data["total"] != float64(2) || len(items) != 1 {
			t.Fatalf("%s: total=%v list=%#v", path, data["total"], items)
		}
		item := items[0].(map[string]any)
		if item["id"] != wantID {
			t.Fatalf("%s: item id=%v, want %v", path, item["id"], wantID)
		}
		assertMatched(item, wantMatched)
		return item
	}

	// Databases without the optional table still return a JSON boolean.
	assertPage("/api/items?noTrack=1&sort=idAsc&pageSize=1", 1, false)
	assertMatched(request(http.MethodGet, "/api/items/1?noTrack=1"), false)
	if srv.DB.Migrator().HasColumn("items", "is_matched") {
		t.Fatal("isMatched must not be persisted as an items column")
	}

	for _, stmt := range []string{
		`CREATE TABLE items_match (item_id INTEGER, folder TEXT, files_inside INTEGER, is_primary INTEGER)`,
		`CREATE INDEX idx_items_match_item_id ON items_match(item_id)`,
		`INSERT INTO items_match VALUES (1, 'folder-a', 3, 1), (1, 'folder-b', 0, 0), (999, 'other', 1, 1)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Multiple folders must not duplicate items or change pagination/counts.
	item := assertPage("/api/items?noTrack=1&sort=idAsc&pageSize=1", 1, true)
	if item["isFavi"] != false {
		t.Fatalf("unfavorited item isFavi=%#v", item["isFavi"])
	}
	assertPage("/api/items?noTrack=1&sort=idAsc&pageSize=1&page=2", 2, false)
	assertMatched(request(http.MethodGet, "/api/items/1?noTrack=1"), true)
	assertMatched(request(http.MethodGet, "/api/items/2?noTrack=1"), false)

	request(http.MethodPost, "/api/items/1/favorite")
	favorites := request(http.MethodGet, "/api/favorites?noTrack=1")
	items := favorites["list"].([]any)
	if favorites["total"] != float64(1) || len(items) != 1 {
		t.Fatalf("favorites total=%v list=%#v", favorites["total"], items)
	}
	favorite := items[0].(map[string]any)
	assertMatched(favorite, true)
	if favorite["isFavi"] != true {
		t.Fatalf("favorite isFavi=%#v", favorite["isFavi"])
	}

	if err := srv.DB.Exec("DELETE FROM items_match WHERE item_id = 1").Error; err != nil {
		t.Fatal(err)
	}
	assertPage("/api/items?noTrack=1&sort=idAsc&pageSize=1", 1, false)
	assertMatched(request(http.MethodGet, "/api/items/1?noTrack=1"), false)
}

func TestItemsMatchedFilterComposesWithFavoritesAndPagination(t *testing.T) {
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
	for _, stmt := range []string{
		`INSERT INTO items(id,base,category,name,title,date,tag,tag2,tag3,content,images)
		 VALUES (3,'wallpaper','hd','matched-extra','Matched Extra','2026-01-02','','','','',''),
		        (4,'wallpaper','hd','unmatched-extra','Unmatched Extra','2026-01-03','','','','','')`,
		`INSERT INTO itemfavi(user_id,item_id,expired) VALUES (1,1,0),(1,2,0),(1,3,1),(2,3,0)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}

	assertList := func(t *testing.T, path string, wantMatched bool, wantIDs []int64, wantTotal int64, wantPages int, matchTableExists bool) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", path, w.Code, w.Body.String())
		}
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Matched *bool `json:"matched"`
				Total   int64 `json:"total"`
				Pages   int   `json:"pages"`
				List    []struct {
					ID        int64 `json:"id"`
					IsMatched bool  `json:"isMatched"`
				} `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if !resp.Success || resp.Data.Matched == nil || *resp.Data.Matched != wantMatched {
			t.Fatalf("%s: expected success and matched=%v, body=%s", path, wantMatched, w.Body.String())
		}
		gotIDs := make([]int64, 0, len(resp.Data.List))
		for _, item := range resp.Data.List {
			gotIDs = append(gotIDs, item.ID)
			if item.IsMatched != (matchTableExists && (item.ID == 1 || item.ID == 3)) {
				t.Fatalf("%s: item %d isMatched=%v", path, item.ID, item.IsMatched)
			}
		}
		if !slices.Equal(gotIDs, wantIDs) || resp.Data.Total != wantTotal || resp.Data.Pages != wantPages {
			t.Fatalf("%s: ids=%v total=%d pages=%d, want %v %d %d", path, gotIDs, resp.Data.Total, resp.Data.Pages, wantIDs, wantTotal, wantPages)
		}
	}

	assertList(t, "/api/items?noTrack=1&matched=true", true, nil, 0, 0, false)
	assertList(t, "/api/items?noTrack=1&sort=idAsc", false, []int64{1, 2, 3, 4}, 4, 1, false)
	for _, stmt := range []string{
		`CREATE TABLE items_match (item_id INTEGER, folder TEXT, files_inside INTEGER, is_primary INTEGER)`,
		`CREATE INDEX idx_items_match_item_id ON items_match(item_id)`,
		`INSERT INTO items_match VALUES (1,'folder-a',3,1),(1,'folder-b',0,0),(3,'folder-c',0,0)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name    string
		path    string
		matched bool
		ids     []int64
		total   int64
		pages   int
	}{
		{"off", "/api/items?sort=idAsc", false, []int64{1, 2, 3, 4}, 4, 1},
		{"explicit false", "/api/items?matched=false&sort=idAsc", false, []int64{1, 2, 3, 4}, 4, 1},
		{"matched", "/api/items?matched=true&sort=idAsc", true, []int64{1, 3}, 2, 1},
		{"boolean alias", "/api/items?matched=1&sort=idAsc", true, []int64{1, 3}, 2, 1},
		{"favorites", "/api/items?favi=true&sort=idAsc", false, []int64{1, 2}, 2, 1},
		{"intersection", "/api/items?favi=true&matched=true&sort=idAsc", true, []int64{1}, 1, 1},
		{"favorites endpoint", "/api/favorites?matched=true&sort=idAsc", true, []int64{1}, 1, 1},
		{"page one", "/api/items?matched=true&sort=idAsc&pageSize=1", true, []int64{1}, 2, 2},
		{"page two", "/api/items?matched=true&sort=idAsc&pageSize=1&page=2", true, []int64{3}, 2, 2},
		{"and filter", "/api/items?matched=true&keyword=plain", true, nil, 0, 0},
		{"or text group", "/api/items?matched=true&category=hd&keyword=plain&matchMode=or", true, []int64{3}, 1, 1},
		{"scalar filter", "/api/items?matched=true&base=other", true, nil, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertList(t, tc.path+"&noTrack=1", tc.matched, tc.ids, tc.total, tc.pages, true)
		})
	}
}
