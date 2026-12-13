package handler

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"lsdb-go/backend/internal/config"
	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

type systemPlayerTestRunner struct {
	calls int
	err   error
}

func (r *systemPlayerTestRunner) Start(string, ...string) error         { r.calls++; return r.err }
func (r *systemPlayerTestRunner) Run(string, ...string) (string, error) { r.calls++; return "", r.err }

func TestSystemPlayerHandler(t *testing.T) {
	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO items(id,base,category,name,trailer) VALUES (1,'video','example','sample','clip.mp4')`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT)`,
		`INSERT INTO items_match VALUES(1,'matched')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rootA, rootB, resources, scripts := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(rootA, "matched", "video.mp4"), filepath.Join(rootB, "matched", "video.mp4"), filepath.Join(resources, "video", "example", "sample", "clip.mp4"), filepath.Join(scripts, "windows", "playvideo.ps1")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settings := repository.NewSettingRepository(db)
	encoded, _ := json.Marshal([]string{rootA, rootB})
	if err := settings.Set("items_match_list", string(encoded)); err != nil {
		t.Fatal(err)
	}
	items := repository.NewItemRepository(db)
	videoService := service.NewMatchedVideoService(items, service.NewConfigService(settings, config.Config{}))
	runner := &systemPlayerTestRunner{}
	commands := service.NewCommandServiceWithRunner(resources, scripts, "windows", runner)
	handler := NewSystemPlayerHandler(service.NewSystemPlayerService(items, service.NewResourceService(resources), videoService, commands))
	router := gin.New()
	router.GET("/availability", handler.Availability)
	router.POST("/items/:id/play", handler.Play)
	request := func(method, path, body, remote, forwarded string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")
		if forwarded != "" {
			req.Header.Set("X-Forwarded-For", forwarded)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d %s", method, path, w.Code, status, w.Body.String())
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
	if data := request("GET", "/availability", "", "127.0.0.1:1234", "", 200); data["available"] != true {
		t.Fatal("local player unavailable")
	}
	if data := request("GET", "/availability", "", "192.0.2.1:1234", "127.0.0.1", 200); data["available"] != false {
		t.Fatal("remote player available")
	}
	matched := `{"source":"matched","root":1,"folder":"matched","filename":"video.mp4"}`
	if data := request("POST", "/items/1/play", matched, "127.0.0.1:1234", "", 200); data["started"] != true {
		t.Fatal("start response missing")
	}
	request("POST", "/items/1/play", `{"source":"trailer","filename":"ignored"}`, "127.0.0.1:1234", "", 200)
	if runner.calls != 2 {
		t.Fatalf("launches=%d want 2", runner.calls)
	}
	request("POST", "/items/1/play", matched, "192.0.2.1:1234", "127.0.0.1", 403)
	request("POST", "/items/1/play", matched, "127.0.0.1:1234", "192.0.2.1", 403)
	for _, test := range []struct {
		path, body string
		status     int
	}{
		{"/items/1/play", `{"source":"matched","folder":"matched","filename":"video.mp4"}`, 400},
		{"/items/1/play", `{"source":"matched","root":0,"folder":"../outside","filename":"video.mp4"}`, 400},
		{"/items/1/play", `{"source":"matched","root":0,"folder":"matched","filename":"missing.mp4"}`, 404},
		{"/items/1/play", `{"source":"matched","root":0,"folder":"other","filename":"video.mp4"}`, 404},
		{"/items/999/play", `{"source":"trailer"}`, 404},
		{"/items/0/play", `{"source":"trailer"}`, 400},
	} {
		request("POST", test.path, test.body, "127.0.0.1:1234", "", test.status)
	}
	if runner.calls != 2 {
		t.Fatal("invalid requests launched the player")
	}
	runner.err = errors.New("failed to launch")
	request("POST", "/items/1/play", matched, "127.0.0.1:1234", "", 500)
}
