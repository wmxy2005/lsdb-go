package service

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func newStatsTestService(t *testing.T) (*StatsService, *gorm.DB) {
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
	return NewStatsService(repository.NewVisitStatRepository(db)), db
}

func TestStatsServiceRecordListQuery(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{
		UserID:   1,
		Base:     "b1",
		Keyword:  []string{"k1", "k2"},
		Category: []string{"c1"},
		Tag:      []string{"t1"},
	})
	// Same-day repeat of k1: refreshes the existing row instead of adding one.
	svc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"k1"}})

	stats, err := svc.VisitStats(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Kinds[VisitKindKeyword]) != 2 {
		t.Fatalf("expected 2 keyword entries, got %+v", stats.Kinds[VisitKindKeyword])
	}
	for _, entry := range stats.Kinds[VisitKindKeyword] {
		if entry.Count != 1 {
			t.Fatalf("expected same-day repeats to count once, got %+v", entry)
		}
	}
	if len(stats.Kinds[VisitKindBase]) != 1 || stats.Kinds[VisitKindBase][0].Value != "b1" {
		t.Fatalf("expected base b1, got %+v", stats.Kinds[VisitKindBase])
	}
	if len(stats.Kinds[VisitKindSubcategory]) != 0 {
		t.Fatalf("expected no subcategory entries, got %+v", stats.Kinds[VisitKindSubcategory])
	}
	if len(stats.Users) != 1 || stats.Users[0].ID != 1 {
		t.Fatalf("expected users [1], got %+v", stats.Users)
	}
}

func TestStatsServiceRecordWritesLogs(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 3, Keyword: []string{"k1", "k2"}})

	logsResult, err := svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logsResult.List) != 2 || logsResult.Total != 2 {
		t.Fatalf("expected 2 log rows, got %+v", logsResult)
	}
	for _, entry := range logsResult.List {
		if entry.UserID != 3 {
			t.Fatalf("expected user 3, got %+v", entry)
		}
		if entry.VisitedAt == "" {
			t.Fatalf("expected visitedAt set, got %+v", entry)
		}
	}

	pageTwo, err := svc.VisitLogs(0, "", "", 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pageTwo.List) != 1 || pageTwo.Pages != 2 {
		t.Fatalf("expected paged result 1 row / 2 pages, got %+v", pageTwo)
	}

	only9, err := svc.VisitLogs(9, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(only9.List) != 0 || only9.Total != 0 {
		t.Fatalf("expected no logs for user 9, got %+v", only9)
	}
}

func TestStatsServiceVisitLogsKindFilter(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"k1"}, Tag: []string{"t1"}})

	onlyKeyword, err := svc.VisitLogs(0, VisitKindKeyword, "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(onlyKeyword.List) != 1 || onlyKeyword.List[0].Kind != VisitKindKeyword {
		t.Fatalf("expected only keyword logs, got %+v", onlyKeyword.List)
	}

	invalidKind, err := svc.VisitLogs(0, "bogus", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(invalidKind.List) != 2 {
		t.Fatalf("expected unknown kind to mean no filter, got %+v", invalidKind.List)
	}
}

func TestStatsServicePerUserFilter(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"shared"}})
	svc.RecordListQuery(model.ItemQuery{UserID: 2, Keyword: []string{"shared"}})

	all, err := svc.VisitStats(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if all.Kinds[VisitKindKeyword][0].Count != 2 {
		t.Fatalf("expected combined count 2, got %+v", all.Kinds[VisitKindKeyword])
	}
	if len(all.Users) != 2 {
		t.Fatalf("expected 2 users, got %+v", all.Users)
	}

	only1, err := svc.VisitStats(1, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if only1.Kinds[VisitKindKeyword][0].Count != 1 {
		t.Fatalf("expected user 1 count 1, got %+v", only1.Kinds[VisitKindKeyword])
	}
}

func TestStatsServiceRecordListQueryEmptyIsNoop(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 1, Favi: true, Page: 1, PageSize: 20})

	stats, err := svc.VisitStats(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for kind, entries := range stats.Kinds {
		if len(entries) != 0 {
			t.Fatalf("expected no entries for %s, got %+v", kind, entries)
		}
	}
	logs, err := svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.List) != 0 {
		t.Fatalf("expected no logs, got %+v", logs)
	}
}

func TestStatsServiceVisitStatsAlwaysHasAllKinds(t *testing.T) {
	svc, _ := newStatsTestService(t)

	stats, err := svc.VisitStats(0, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range visitKinds {
		if _, ok := stats.Kinds[kind]; !ok {
			t.Fatalf("expected kind %s present", kind)
		}
	}
}

func TestStatsServiceVisitStatsLimit(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"a", "b", "c"}})

	stats, err := svc.VisitStats(0, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Kinds[VisitKindKeyword]) != 2 {
		t.Fatalf("expected limit 2, got %d", len(stats.Kinds[VisitKindKeyword]))
	}
}

func TestStatsServiceItemVisitLabel(t *testing.T) {
	svc, db := newStatsTestService(t)

	if err := db.Exec(`INSERT INTO items(id,base,category,name,title) VALUES(7,'b','c','n7','Item Seven')`).Error; err != nil {
		t.Fatal(err)
	}
	svc.RecordItemVisit(7, 1)
	svc.RecordItemVisit(999, 1)

	stats, err := svc.VisitStats(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	items := stats.Kinds[VisitKindItem]
	if len(items) != 2 {
		t.Fatalf("expected 2 item entries, got %+v", items)
	}
	byValue := map[string]VisitStatEntry{}
	for _, e := range items {
		byValue[e.Value] = e
	}
	if e := byValue["7"]; e.Label == nil || *e.Label != "Item Seven" {
		t.Fatalf("expected label for item 7, got %+v", e)
	}
	if e := byValue["999"]; e.Label != nil {
		t.Fatalf("expected nil label for deleted item, got %+v", e)
	}

	logs, err := svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range logs.List {
		if entry.Value == "7" && (entry.Label == nil || *entry.Label != "Item Seven") {
			t.Fatalf("expected log label for item 7, got %+v", entry)
		}
	}
}

func TestStatsServiceClearBefore(t *testing.T) {
	svc, db := newStatsTestService(t)

	sevenMonthsAgo := time.Now().AddDate(0, -7, 0).Format("2006-01-02 15:04:05")
	oneMonthAgo := time.Now().AddDate(0, -1, 0).Format("2006-01-02 15:04:05")
	if err := db.Create(&[]model.VisitLog{
		{UserID: 1, Kind: VisitKindKeyword, Value: "ancient", VisitedAt: sevenMonthsAgo},
		{UserID: 1, Kind: VisitKindKeyword, Value: "recent", VisitedAt: oneMonthAgo},
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.ClearVisitStats("6m"); err != nil {
		t.Fatal(err)
	}

	logs, err := svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.List) != 1 || logs.List[0].Value != "recent" {
		t.Fatalf("expected only the recent row to survive a 6m clear, got %+v", logs.List)
	}

	if err := svc.ClearVisitStats("bogus"); err != nil {
		t.Fatal(err)
	}
	logs, err = svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.List) != 0 {
		t.Fatalf("expected unknown scope to clear everything, got %+v", logs.List)
	}
}

func TestStatsServiceClear(t *testing.T) {
	svc, _ := newStatsTestService(t)

	svc.RecordListQuery(model.ItemQuery{UserID: 1, Keyword: []string{"x"}})
	if err := svc.ClearVisitStats(""); err != nil {
		t.Fatal(err)
	}
	stats, err := svc.VisitStats(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Kinds[VisitKindKeyword]) != 0 {
		t.Fatalf("expected empty after clear, got %+v", stats.Kinds[VisitKindKeyword])
	}
	logs, err := svc.VisitLogs(0, "", "", 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.List) != 0 {
		t.Fatalf("expected empty logs after clear, got %+v", logs)
	}
}
