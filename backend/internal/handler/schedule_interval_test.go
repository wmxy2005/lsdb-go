package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

func TestScheduleIntervalHTTPValidationAndUpdates(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "interval.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	scripts := t.TempDir()
	if err := os.MkdirAll(filepath.Join(scripts, "windows"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scripts, "windows", "shutdown.ps1"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	commands := service.NewCommandServiceWithRunner(t.TempDir(), scripts, "windows", service.ExecCommandRunner{})
	schedules := service.NewScheduleService(repository.NewCmdScheduleRepository(db), commands)
	h := NewScheduleHandler(schedules)
	router := gin.New()
	router.POST("/schedules", h.Create)
	router.PUT("/schedules/:id", h.Update)
	router.GET("/schedules", h.List)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	decode := func(w *httptest.ResponseRecorder) model.CmdSchedule {
		var response struct{ Data model.CmdSchedule }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	var existing model.CmdSchedule
	for _, hours := range []int{0, 1, 24} {
		body := fmt.Sprintf(`{"name":"shutdown","kind":"startup","intervalHours":%d,"notifyEnabled":%t}`, hours, hours == 1)
		w := request("POST", "/schedules", body)
		row := decode(w)
		if w.Code != 200 || row.IntervalHours != hours || row.NotifyEnabled != (hours == 1) {
			t.Fatalf("valid interval %d: %d %s", hours, w.Code, w.Body)
		}
		if hours == 1 {
			existing = row
		}
	}
	for _, hours := range []string{"-1", "25", "1.5", `"1"`} {
		body := fmt.Sprintf(`{"name":"shutdown","kind":"startup","intervalHours":%s}`, hours)
		if w := request("POST", "/schedules", body); w.Code != 400 {
			t.Fatalf("invalid interval %s: %d %s", hours, w.Code, w.Body)
		}
		if w := request("PUT", fmt.Sprintf("/schedules/%d", existing.ID), body); w.Code != 400 {
			t.Fatalf("invalid interval update %s: %d %s", hours, w.Code, w.Body)
		}
	}
	base := fmt.Sprintf("/schedules/%d", existing.ID)
	for _, body := range []string{`{"name":"shutdown","kind":"startup"}`, `{"enabled":false}`} {
		w := request("PUT", base, body)
		if w.Code != 200 || decode(w).IntervalHours != 1 || !decode(w).NotifyEnabled {
			t.Fatalf("omitted interval changed configuration: %d %s", w.Code, w.Body)
		}
	}
	if w := request("GET", "/schedules", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"intervalHours":1`) || !strings.Contains(w.Body.String(), `"intervalHours":24`) {
		t.Fatalf("list omitted intervals: %d %s", w.Code, w.Body)
	}
	w := request("PUT", base, `{"name":"shutdown","kind":"startup","intervalHours":0}`)
	if w.Code != 200 || decode(w).IntervalHours != 0 || !decode(w).NotifyEnabled {
		t.Fatalf("clear interval: %d %s", w.Code, w.Body)
	}
	for _, value := range []string{`"true"`, "1", "{}"} {
		body := fmt.Sprintf(`{"name":"shutdown","kind":"startup","notifyEnabled":%s}`, value)
		if w := request("POST", "/schedules", body); w.Code != 400 {
			t.Fatalf("invalid notification boolean %s: %d %s", value, w.Code, w.Body)
		}
		if w := request("PUT", base, body); w.Code != 400 {
			t.Fatalf("invalid notification boolean update %s: %d %s", value, w.Code, w.Body)
		}
	}
	w = request("PUT", base, `{"name":"shutdown","kind":"startup","notifyEnabled":false}`)
	if w.Code != 200 || decode(w).NotifyEnabled {
		t.Fatalf("disable notifications: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/schedules", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"notifyEnabled":false`) {
		t.Fatalf("list omitted notification setting: %d %s", w.Code, w.Body)
	}
}
