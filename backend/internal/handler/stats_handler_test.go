package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/service"
)

func newStatsTestRouter(t *testing.T) (*gin.Engine, *service.StatsService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	statsSvc := service.NewStatsService(repository.NewVisitStatRepository(db))
	statsHandler := NewStatsHandler(statsSvc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/stats/logs", statsHandler.ListLogs)
	return r, statsSvc
}

func TestStatsHandlerListLogsKindFilter(t *testing.T) {
	r, statsSvc := newStatsTestRouter(t)

	statsSvc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"k1"}, Tag: []string{"t1"}})

	get := func(url string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var body struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if !body.Success {
			t.Fatalf("expected success, got %s", w.Body.String())
		}
		return body.Data
	}

	all := get("/api/stats/logs")
	if list, _ := all["list"].([]any); len(list) != 2 {
		t.Fatalf("expected 2 logs without filter, got %v", all["list"])
	}

	filtered := get("/api/stats/logs?kind=keyword")
	list, _ := filtered["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected 1 keyword log, got %v", filtered["list"])
	}
	row, _ := list[0].(map[string]any)
	if row["kind"] != "keyword" || row["value"] != "k1" {
		t.Fatalf("expected keyword/k1, got %v", row)
	}
	if total, _ := filtered["total"].(float64); total != 1 {
		t.Fatalf("expected filtered total 1, got %v", filtered["total"])
	}

	bogus := get("/api/stats/logs?kind=bogus")
	if list, _ := bogus["list"].([]any); len(list) != 2 {
		t.Fatalf("expected unknown kind to mean no filter, got %v", bogus["list"])
	}
}
