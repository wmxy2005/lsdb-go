package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

type scheduleHandlerStreamRunner struct {
	started chan struct{}
	release chan struct{}
}

func (r scheduleHandlerStreamRunner) Run(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
	emit("working")
	r.started <- struct{}{}
	select {
	case <-r.release:
		return "working", nil
	case <-ctx.Done():
		return "working", ctx.Err()
	}
}

func TestScheduleHandlerExecutionLifecycleAndCursor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "schedule.db"))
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
	if err := os.WriteFile(filepath.Join(scripts, "windows", "shutdown.ps1"), []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	runner := scheduleHandlerStreamRunner{started: make(chan struct{}, 1), release: make(chan struct{})}
	commands := service.NewCommandServiceWithDependencies(t.TempDir(), scripts, "windows", service.ExecCommandRunner{}, runner, time.Now, time.Minute, 16)
	schedules := service.NewScheduleService(repository.NewCmdScheduleRepository(db), commands)
	interval := 6
	row, err := schedules.Create(service.ScheduleInput{Name: "shutdown", Kind: "once", RunAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), IntervalHours: &interval})
	if err != nil {
		t.Fatal(err)
	}
	h := NewScheduleHandler(schedules)
	router := gin.New()
	router.GET("/schedules", h.List)
	router.GET("/schedules/:id/result", h.Result)
	router.POST("/schedules/:id/run", h.RunNow)
	router.PUT("/schedules/:id", h.Update)
	router.DELETE("/schedules/:id", h.Delete)
	router.GET("/cmd/:name/stream", NewCommandHandler(commands).Stream)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	base := fmt.Sprintf("/schedules/%d", row.ID)
	if w := request("GET", base+"/result", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":null`) {
		t.Fatalf("empty result: %d %s", w.Code, w.Body)
	}
	if w := request("GET", base+"/result?completed=invalid", ""); w.Code != 400 {
		t.Fatalf("invalid completed flag: %d %s", w.Code, w.Body)
	}
	for _, id := range []string{"0", "bad"} {
		if w := request("GET", "/schedules/"+id+"/result", ""); w.Code != 400 {
			t.Fatalf("invalid ID: %d", w.Code)
		}
	}
	if w := request("GET", "/schedules/999/result", ""); w.Code != 404 {
		t.Fatalf("missing task: %d", w.Code)
	}
	first := request("POST", base+"/run", "")
	var started struct {
		Data service.ScheduleRunStartResult
	}
	if err := json.Unmarshal(first.Body.Bytes(), &started); err != nil || first.Code != 200 || started.Data.ProcessID == "" {
		t.Fatalf("start: %s %v", first.Body, err)
	}
	defer commands.CancelCommandTask(started.Data.ProcessID)
	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	if w := request("POST", base+"/run", ""); w.Body.String() != first.Body.String() {
		t.Fatalf("duplicate execution: %s", w.Body)
	}
	intervalUpdate := fmt.Sprintf(`{"name":"shutdown","kind":"once","runAt":%q,"intervalHours":12}`, row.RunAt)
	if w := request("PUT", base, intervalUpdate); w.Code != 409 {
		t.Fatalf("running interval update: %d %s", w.Code, w.Body)
	}
	if w := request("GET", base+"/result", ""); !strings.Contains(w.Body.String(), `"status":"running"`) || !strings.Contains(w.Body.String(), `"output":"working"`) {
		t.Fatalf("live result: %s", w.Body)
	}
	if w := request("GET", base+"/result?completed=true", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":null`) {
		t.Fatalf("first running task has a completed result: %d %s", w.Code, w.Body)
	}
	if w := request("GET", base+"/result?completed=false", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"running"`) {
		t.Fatalf("explicit current result: %d %s", w.Code, w.Body)
	}
	if w := request("GET", "/schedules", ""); !strings.Contains(w.Body.String(), `"running":true`) || strings.Contains(w.Body.String(), "working") {
		t.Fatalf("list: %s", w.Body)
	}
	input := fmt.Sprintf(`{"name":"shutdown","kind":"once","runAt":%q,"description":"changed"}`, row.RunAt)
	if w := request("PUT", base, input); w.Code != 409 {
		t.Fatalf("edit running: %d %s", w.Code, w.Body)
	}
	if w := request("DELETE", base, ""); w.Code != 409 {
		t.Fatalf("delete running: %d %s", w.Code, w.Body)
	}
	input = fmt.Sprintf(`{"name":"shutdown","kind":"once","runAt":%q,"enabled":false}`, row.RunAt)
	if w := request("PUT", base, input); w.Code != 200 {
		t.Fatalf("toggle running: %d %s", w.Code, w.Body)
	}
	if w := request("PUT", base, `{"enabled":true}`); w.Code != 200 {
		t.Fatalf("enabled-only update: %d %s", w.Code, w.Body)
	}
	close(runner.release)
	deadline := time.Now().Add(time.Second)
	for {
		w := request("GET", base+"/result", "")
		if strings.Contains(w.Body.String(), `"status":"ok"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("result did not finish: %s", w.Body)
		}
		time.Sleep(time.Millisecond)
	}
	if w := request("PUT", base, `{"enabled":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"lastStatus":"ok"`) {
		t.Fatalf("enabled-only update after completion: %d %s", w.Code, w.Body)
	}
	if w := request("GET", base+"/result?completed=true", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"ok"`) || !strings.Contains(w.Body.String(), `"output":"working"`) {
		t.Fatalf("completed endpoint after finish: %d %s", w.Code, w.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/cmd/shutdown/stream?processId="+started.Data.ProcessID, nil)
	req.Header.Set("Last-Event-ID", started.Data.ProcessID+"-1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || strings.Contains(w.Body.String(), "event: log") || !strings.Contains(w.Body.String(), "event: done") {
		t.Fatalf("cursor replay: %d %s", w.Code, w.Body)
	}
}
