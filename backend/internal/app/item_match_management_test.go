package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestMatchSettingsScanImportAndMaintenance(t *testing.T) {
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
	token := registerAndLogin(t, srv)
	request := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		var payload string
		if value, ok := body.(string); ok {
			payload = value
		} else if body != nil {
			encoded, _ := json.Marshal(body)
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
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result.Data
	}
	assertSummary := func(raw any, subcategory string, thumbnail any, tags ...string) {
		t.Helper()
		item := raw.(map[string]any)
		got, ok := item["tags"].([]any)
		if item["subcategory"] != subcategory || item["thumbnail"] != thumbnail || !ok || len(got) != len(tags) {
			t.Fatalf("unexpected summary: %#v", item)
		}
		for i, tag := range tags {
			if got[i] != tag {
				t.Fatalf("unexpected tags: %#v want %v", got, tags)
			}
		}
	}
	for _, path := range []string{"/api/settings/items-match", "/api/items-match"} {
		w := httptest.NewRecorder()
		srv.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 401 {
			t.Fatal("settings/matches must require auth")
		}
	}
	w := httptest.NewRecorder()
	srv.Router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/items-match/open-folder", nil))
	if w.Code != 401 {
		t.Fatal("opening match folders must require auth")
	}
	request("POST", "/api/items-match/open-folder", `{"folder":"missing"}`, 404)
	request("POST", "/api/items-match/open-folder", `{"folder":"../outside"}`, 400)
	request("POST", "/api/items-match/open-folder", `{}`, 400)
	request("POST", "/api/items-match/open-folder", `{"folder":42}`, 400)
	initial := request("GET", "/api/items-match", nil, 200)
	if initial["total"] != float64(0) {
		t.Fatal("optional match table should be empty")
	}
	request("PUT", "/api/settings/items-match", `{"paths":null}`, 400)
	request("PUT", "/api/settings/items-match", `{"paths":[""]}`, 400)
	request("PUT", "/api/settings/items-match", `{"paths":[1]}`, 400)
	rootA, rootB := filepath.Join(tmp, "root-a"), filepath.Join(tmp, "root-b")
	for _, folder := range []string{"032026_01-10MU", "071926-001-CARIB", "unknown", "existing", "orphan", "existing-second"} {
		if err := os.MkdirAll(filepath.Join(rootA, folder, "child"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rootA, folder, "video.mp4"), []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(rootB, "032026_01-10MU"), 0755); err != nil {
		t.Fatal(err)
	}
	settings := request("PUT", "/api/settings/items-match", map[string]any{"paths": []string{rootA, rootA, rootB, filepath.Join(tmp, "offline")}}, 200)
	if len(settings["paths"].([]any)) != 3 {
		t.Fatal("root settings should deduplicate paths")
	}
	for _, stmt := range []string{
		`INSERT INTO items(id,name,category,title) VALUES (3,'032026_01','10musume','First'),(4,'10musume-032026_01','tag','Second'),(5,'071926-001','caribbeancom','Other')`,
		`UPDATE items SET subcategory='nested',thumbnail='cover.jpg',tag=' first ; second ; first ;; third ',tag2='excluded',tag3='also excluded' WHERE id=3`,
		`UPDATE items SET tag=' ; ; ' WHERE id=4`,
		`UPDATE items SET tag='single' WHERE id=5`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
		`INSERT INTO items_match VALUES(1,'existing',7),(999,'orphan',1),(2,'existing-second',11)`,
	} {
		if err := srv.DB.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	scan := request("POST", "/api/items-match/scan", nil, 200)
	folders := scan["folders"].([]any)
	if len(folders) != 3 || scan["skipped"] != float64(3) || len(scan["warnings"].([]any)) != 1 {
		t.Fatalf("scan=%#v", scan)
	}
	for _, value := range folders {
		folder := value.(map[string]any)
		if folder["folder"] == "032026_01-10MU" {
			if len(folder["sources"].([]any)) != 2 || len(folder["candidates"].([]any)) != 2 {
				t.Fatal("same root folder and all matching items must be merged")
			}
			candidates := folder["candidates"].([]any)
			if candidates[0].(map[string]any)["id"] != float64(3) || candidates[1].(map[string]any)["id"] != float64(4) {
				t.Fatal("summary metadata must not change candidate ranking")
			}
			assertSummary(candidates[0], "nested", "cover.jpg", "first", "second", "third")
			assertSummary(candidates[1], "", nil)
		}
		if folder["folder"] == "071926-001-CARIB" {
			assertSummary(folder["candidates"].([]any)[0], "", nil, "single")
		}
		if strings.HasSuffix(folder["folder"].(string), "/child") {
			t.Fatal("empty child directory became a candidate")
		}
	}
	// Invalid candidates roll back the entire batch, even if a valid pair came first.
	request("POST", "/api/items-match/import", map[string]any{"matches": []map[string]any{{"folder": "032026_01-10MU", "itemId": 3}, {"folder": "unknown", "itemId": 3}}}, 409)
	var count int64
	srv.DB.Table("items_match").Where("folder=?", "032026_01-10MU").Count(&count)
	if count != 0 {
		t.Fatal("partial import must roll back")
	}
	request("POST", "/api/items-match/import", `{"matches":[{"folder":"../outside","itemId":3}]}`, 400)
	request("POST", "/api/items-match/import", `{"matches":[]}`, 400)
	importBody := map[string]any{"matches": []map[string]any{{"folder": "032026_01-10MU", "itemId": 3}, {"folder": "032026_01-10MU", "itemId": 4}}}
	result := request("POST", "/api/items-match/import", importBody, 200)
	if result["added"] != float64(2) || result["skipped"] != float64(0) {
		t.Fatalf("import=%#v", result)
	}
	result = request("POST", "/api/items-match/import", importBody, 200)
	if result["added"] != float64(0) || result["skipped"] != float64(2) {
		t.Fatal("retry must skip existing folders")
	}
	page := request("GET", "/api/items-match?keyword=First&page=1&pageSize=1", nil, 200)
	ignored := request("POST", "/api/items-match/import", map[string]any{"matches": []map[string]any{{"folder": "orphan", "itemId": 3}, {"folder": "existing", "itemId": 3}}}, 200)
	if ignored["added"] != float64(0) || ignored["skipped"] != float64(2) {
		t.Fatal("all existing folders must be ignored regardless of the selected or missing item")
	}
	if page["total"] != float64(1) || len(page["list"].([]any)) != 1 {
		t.Fatalf("search/pagination=%#v", page)
	}
	record := page["list"].([]any)[0].(map[string]any)
	assertSummary(record["item"], "nested", "cover.jpg", "first", "second", "third")
	id := int(record["id"].(float64))
	idPath := fmtInt(id)
	if record["filesInside"] != float64(1) || record["item"].(map[string]any)["name"] != "032026_01" {
		t.Fatal("record summary/count missing")
	}
	original := map[string]any{"itemId": record["itemId"], "folder": record["folder"]}
	updated := request("PUT", "/api/items-match/"+idPath, map[string]any{"itemId": 5, "folder": "offline-edit", "original": original}, 200)
	assertSummary(updated["item"], "", nil, "single")
	if updated["filesInside"] != nil || updated["modifiedAt"] != nil || updated["itemId"] != float64(5) {
		t.Fatal("an unreadable new folder must have unknown statistics")
	}
	request("PUT", "/api/items-match/"+idPath, map[string]any{"itemId": 3, "folder": "stale", "original": original}, 409)
	request("DELETE", "/api/items-match/"+idPath, map[string]any{"original": original}, 409)
	request("PUT", "/api/items-match/"+idPath, `{"itemId":3,"folder":"folder","original":{}}`, 400)
	newOriginal := map[string]any{"itemId": 5, "folder": "offline-edit"}
	request("PUT", "/api/items-match/"+idPath, map[string]any{"itemId": 2, "folder": "existing-second", "original": newOriginal}, 409)
	request("PUT", "/api/items-match/"+idPath, map[string]any{"itemId": 9999, "folder": "folder", "original": newOriginal}, 400)
	request("DELETE", "/api/items-match/"+idPath, map[string]any{"original": newOriginal}, 200)
	request("DELETE", "/api/items-match/"+idPath, map[string]any{"original": newOriginal}, 404)
	orphans := request("GET", "/api/items-match?keyword=orphan", nil, 200)["list"].([]any)
	if len(orphans) != 1 || orphans[0].(map[string]any)["item"] != nil {
		t.Fatal("orphan record must remain visible")
	}
	orphan := orphans[0].(map[string]any)
	repaired := request("PUT", "/api/items-match/"+fmtInt(int(orphan["id"].(float64))), map[string]any{"itemId": 1, "folder": "repaired-offline", "original": map[string]any{"itemId": orphan["itemId"], "folder": orphan["folder"]}}, 200)
	if repaired["item"] == nil || repaired["filesInside"] != nil || repaired["modifiedAt"] != nil {
		t.Fatal("an orphan association can move to an unreadable folder with unknown statistics")
	}
	other := request("GET", "/api/items-match?keyword=032026_01-10MU", nil, 200)["list"].([]any)
	if len(other) != 1 {
		t.Fatal("one remaining association must still exclude the folder")
	}
	remaining := other[0].(map[string]any)
	request("DELETE", "/api/items-match/"+fmtInt(int(remaining["id"].(float64))), map[string]any{"original": map[string]any{"itemId": remaining["itemId"], "folder": remaining["folder"]}}, 200)
	scan = request("POST", "/api/items-match/scan", nil, 200)
	if scan["skipped"] != float64(2) || len(scan["folders"].([]any)) != 4 {
		t.Fatal("last association removal must allow scanning the folder again")
	}
	var stored int64
	srv.DB.Raw("SELECT files_inside FROM items_match WHERE item_id=1 AND folder='existing'").Scan(&stored)
	if stored != 1 {
		t.Fatal("scanning must refresh existing associations' file counts")
	}
}

func fmtInt(value int) string { return strconv.Itoa(value) }
