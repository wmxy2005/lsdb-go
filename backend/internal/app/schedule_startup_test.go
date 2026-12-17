package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

type startupTestRunner func(context.Context, string, []string, func(string)) (string, error)

func (r startupTestRunner) Run(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
	return r(ctx, exe, args, emit)
}

func newStartupTestServer(t *testing.T, runner startupTestRunner) (*Server, int64) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "startup.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	scripts := t.TempDir()
	if err := os.MkdirAll(filepath.Join(scripts, "windows"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scripts, "windows", "startup-test.ps1"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	commands := service.NewCommandServiceWithDependencies(t.TempDir(), scripts, "windows", service.ExecCommandRunner{}, runner, time.Now, time.Minute, 16)
	schedules := service.NewScheduleService(repository.NewCmdScheduleRepository(db), commands)
	row, err := schedules.Create(service.ScheduleInput{Name: "startup-test", Kind: service.ScheduleKindStartup})
	if err != nil {
		t.Fatal(err)
	}
	if err := schedules.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		result, _ := schedules.Result(row.ID)
		if result != nil && result.Status == service.ScheduleStatusRunning {
			commands.CancelCommandTask(result.ProcessID)
			waitStartupServerResult(t, schedules, row.ID)
		}
		schedules.Stop()
	})
	router := gin.New()
	router.GET("/ready", func(c *gin.Context) { c.String(200, "API ready") })
	return &Server{DB: db, Router: router, schedules: schedules}, row.ID
}

func waitStartupServerResult(t *testing.T, schedules *service.ScheduleService, id int64) *service.ScheduleExecutionResult {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		result, err := schedules.Result(id)
		if err != nil {
			t.Fatal(err)
		}
		if result != nil && result.Status != service.ScheduleStatusRunning {
			return result
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("startup execution did not finish")
	return nil
}

func TestServerStartupTaskCanCallListeningAPI(t *testing.T) {
	var url string
	var calls atomic.Int32
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	srv, id := newStartupTestServer(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		calls.Add(1)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/ready", nil)
		if err != nil {
			return "", err
		}
		response, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return "", err
		}
		if response.StatusCode != http.StatusOK {
			return "", fmt.Errorf("HTTP %d", response.StatusCode)
		}
		emit(string(body))
		return string(body), nil
	})
	if result, err := srv.schedules.Result(id); err != nil || result != nil || calls.Load() != 0 {
		t.Fatalf("initialization executed startup task: %#v %v", result, err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	url = "http://" + listener.Addr().String()
	done := make(chan error, 1)
	go func() { done <- srv.serve(listener) }()
	result := waitStartupServerResult(t, srv.schedules, id)
	if result.Status != service.ScheduleStatusOK || result.Output != "API ready" || calls.Load() != 1 {
		t.Fatalf("startup could not use API: %#v calls=%d", result, calls.Load())
	}
	if err := srv.schedules.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("same server triggered startup twice")
	}
	listener.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("server failed to stop")
	}
}

func TestServerListenFailureDoesNotTriggerStartupTask(t *testing.T) {
	var calls atomic.Int32
	srv, id := newStartupTestServer(t, func(context.Context, string, []string, func(string)) (string, error) { calls.Add(1); return "", nil })
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	srv.cfg.Addr = occupied.Addr().String()
	if err := srv.Run(); err == nil {
		t.Fatal("expected bind failure")
	}
	result, err := srv.schedules.Result(id)
	if err != nil || result != nil || calls.Load() != 0 {
		t.Fatalf("bind failure triggered startup execution: %#v %v calls=%d", result, err, calls.Load())
	}
}
