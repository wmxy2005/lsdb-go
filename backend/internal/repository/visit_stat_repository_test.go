package repository

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/database"
	"lsdb-go/backend/internal/model"
)

func openVisitStatTestDB(t *testing.T) *gorm.DB {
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
	return db
}

func visitLog(userID int64, kind, value, at string) model.VisitLog {
	return model.VisitLog{
		UserID: userID, Kind: kind, Value: value,
		VisitedAt: at, VisitedDate: at[:10],
	}
}

func TestVisitStatRepositoryAggregatesCounts(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "foo", "2026-07-25 00:00:00"),
		visitLog(1, "keyword", "foo", "2026-07-26 01:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 {
		t.Fatalf("expected 1 aggregated row, got %d", len(stats))
	}
	if stats[0].Count != 2 {
		t.Fatalf("expected count 2, got %d", stats[0].Count)
	}
	if stats[0].LastVisitAt == nil || *stats[0].LastVisitAt != "2026-07-26 01:00:00" {
		t.Fatalf("expected max visited_at, got %v", stats[0].LastVisitAt)
	}
}

func TestVisitStatRepositorySameDayUpserts(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{visitLog(1, "keyword", "foo", "2026-07-26 08:00:00")}); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertLogs([]model.VisitLog{visitLog(1, "keyword", "foo", "2026-07-26 20:00:00")}); err != nil {
		t.Fatal(err)
	}

	rows, err := repo.ListLogs(0, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected same-day visits to keep a single row, got %d", len(rows))
	}
	if rows[0].VisitedAt != "2026-07-26 20:00:00" {
		t.Fatalf("expected visited_at refreshed, got %q", rows[0].VisitedAt)
	}
	if rows[0].ID != 1 {
		t.Fatalf("expected the original row to be updated in place, got %+v", rows[0])
	}

	stats, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].Count != 1 {
		t.Fatalf("expected same-day visits to count once, got %+v", stats)
	}

	// A different user on the same day keeps its own row.
	if err := repo.InsertLogs([]model.VisitLog{visitLog(2, "keyword", "foo", "2026-07-26 21:00:00")}); err != nil {
		t.Fatal(err)
	}
	total, err := repo.CountLogs(0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("expected 2 rows across users, got %d", total)
	}
}

func TestVisitStatRepositoryListAggregatedSumsAndFilters(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "shared", "2026-07-24 00:00:00"),
		visitLog(1, "keyword", "shared", "2026-07-25 00:30:00"),
		visitLog(2, "keyword", "shared", "2026-07-26 01:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	all, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Count != 3 {
		t.Fatalf("expected combined count 3, got %+v", all)
	}
	if all[0].LastVisitAt == nil || *all[0].LastVisitAt != "2026-07-26 01:00:00" {
		t.Fatalf("expected max visited_at, got %v", all[0].LastVisitAt)
	}

	only2, err := repo.ListAggregated(2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(only2) != 1 || only2[0].Count != 1 {
		t.Fatalf("expected user 2 count 1, got %+v", only2)
	}
}

func TestVisitStatRepositoryKindsDoNotCollide(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "same", "2026-07-26 00:00:00"),
		visitLog(1, "tag", "same", "2026-07-26 00:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 rows for same value under different kinds, got %d", len(stats))
	}
}

func TestVisitStatRepositoryOrdersByCount(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "hot", "2026-07-24 00:00:00"),
		visitLog(1, "keyword", "hot", "2026-07-25 00:00:00"),
		visitLog(1, "keyword", "hot", "2026-07-26 00:00:00"),
		visitLog(1, "keyword", "cold", "2026-07-26 00:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 || stats[0].Value != "hot" || stats[0].Count != 3 {
		t.Fatalf("expected hot(3) first, got %+v", stats)
	}
}

func TestVisitStatRepositoryLogs(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := db.Exec(`INSERT INTO user(id,username,password_hash) VALUES(1,'alice','x')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "first", "2026-07-26 00:00:00"),
		visitLog(2, "tag", "second", "2026-07-26 01:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	logs, err := repo.ListLogs(0, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 logs, got %d", len(logs))
	}
	if logs[0].Value != "second" {
		t.Fatalf("expected newest first, got %+v", logs[0])
	}
	if logs[1].Username == nil || *logs[1].Username != "alice" {
		t.Fatalf("expected username join for user 1, got %+v", logs[1])
	}
	if logs[0].Username != nil {
		t.Fatalf("expected nil username for unknown user, got %q", *logs[0].Username)
	}

	total, err := repo.CountLogs(0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("expected count 2, got %d", total)
	}

	pageTwo, err := repo.ListLogs(0, "", "", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pageTwo) != 1 || pageTwo[0].Value != "first" {
		t.Fatalf("expected offset to return the older row, got %+v", pageTwo)
	}

	only1, err := repo.ListLogs(1, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(only1) != 1 || only1[0].Value != "first" {
		t.Fatalf("expected only user 1 logs, got %+v", only1)
	}
	total1, err := repo.CountLogs(1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if total1 != 1 {
		t.Fatalf("expected user 1 count 1, got %d", total1)
	}

	onlyTag, err := repo.ListLogs(0, "tag", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(onlyTag) != 1 || onlyTag[0].Value != "second" {
		t.Fatalf("expected only tag logs, got %+v", onlyTag)
	}
	totalTag, err := repo.CountLogs(0, "tag", "")
	if err != nil {
		t.Fatal(err)
	}
	if totalTag != 1 {
		t.Fatalf("expected tag count 1, got %d", totalTag)
	}
}

func TestVisitStatRepositoryFromFilter(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "old", "2026-07-10 00:00:00"),
		visitLog(1, "keyword", "new", "2026-07-25 12:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	from := "2026-07-20 00:00:00"

	stats, err := repo.ListAggregated(0, from)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].Value != "new" {
		t.Fatalf("expected only recent aggregate, got %+v", stats)
	}

	logs, err := repo.ListLogs(0, "", from, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Value != "new" {
		t.Fatalf("expected only recent logs, got %+v", logs)
	}

	total, err := repo.CountLogs(0, "", from)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("expected filtered count 1, got %d", total)
	}
}

func TestVisitStatRepositoryStatsUsers(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := db.Exec(`INSERT INTO user(id,username,password_hash) VALUES(1,'alice','x')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "a", "2026-07-26 00:00:00"),
		visitLog(1, "tag", "b", "2026-07-26 00:00:00"),
		visitLog(2, "keyword", "a", "2026-07-26 00:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	users, err := repo.StatsUsers()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 distinct users, got %+v", users)
	}
	if users[0].ID != 1 || users[0].Username == nil || *users[0].Username != "alice" {
		t.Fatalf("expected user 1 alice, got %+v", users[0])
	}
	if users[1].ID != 2 || users[1].Username != nil {
		t.Fatalf("expected user 2 with nil username, got %+v", users[1])
	}
}

func TestVisitStatRepositoryItemTitles(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := db.Exec(`INSERT INTO items(id,base,category,name,title) VALUES(1,'b','c','name-only',''),(2,'b','c','n2','Titled')`).Error; err != nil {
		t.Fatal(err)
	}

	titles, err := repo.ItemTitles([]string{"1", "2", "999"})
	if err != nil {
		t.Fatal(err)
	}
	if titles["1"] != "name-only" {
		t.Fatalf("expected name fallback for item 1, got %q", titles["1"])
	}
	if titles["2"] != "Titled" {
		t.Fatalf("expected title for item 2, got %q", titles["2"])
	}
	if _, ok := titles["999"]; ok {
		t.Fatal("expected missing item to be absent")
	}
}

func TestVisitStatRepositoryClear(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{visitLog(1, "base", "b1", "2026-07-26 00:00:00")}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Clear(""); err != nil {
		t.Fatal(err)
	}
	stats, err := repo.ListAggregated(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 0 {
		t.Fatalf("expected empty stats after clear, got %d rows", len(stats))
	}
	logs, err := repo.ListLogs(0, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected empty logs after clear, got %d rows", len(logs))
	}
}

func TestVisitStatRepositoryIndexes(t *testing.T) {
	db := openVisitStatTestDB(t)

	var indexes []struct{ Name string }
	if err := db.Raw("SELECT name FROM pragma_index_list('visit_logs')").Scan(&indexes).Error; err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, idx := range indexes {
		names[idx.Name] = true
	}
	for _, want := range []string{"idx_visit_logs_user_kind_time", "idx_visit_logs_kind_value"} {
		if !names[want] {
			t.Fatalf("expected index %s, got %v", want, names)
		}
	}
	for _, old := range []string{"idx_visit_logs_user_id", "idx_visit_logs_kind"} {
		if names[old] {
			t.Fatalf("expected obsolete index %s to be dropped, got %v", old, names)
		}
	}
}

func TestVisitStatRepositoryClearBefore(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "old", "2025-01-01 00:00:00"),
		visitLog(1, "keyword", "new", "2026-07-25 00:00:00"),
	}); err != nil {
		t.Fatal(err)
	}

	if err := repo.Clear("2026-01-01 00:00:00"); err != nil {
		t.Fatal(err)
	}

	rows, err := repo.ListLogs(0, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Value != "new" {
		t.Fatalf("expected only the recent row to survive, got %+v", rows)
	}
	if rows[0].ID != 2 {
		t.Fatalf("expected surviving row to keep its id, got %+v", rows[0])
	}
}

func TestVisitStatRepositoryClearResetsAutoincrement(t *testing.T) {
	db := openVisitStatTestDB(t)
	repo := NewVisitStatRepository(db)

	if err := repo.InsertLogs([]model.VisitLog{
		visitLog(1, "keyword", "a", "2026-07-26 00:00:00"),
		visitLog(1, "keyword", "b", "2026-07-26 00:00:00"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Clear(""); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertLogs([]model.VisitLog{visitLog(1, "keyword", "c", "2026-07-26 00:00:00")}); err != nil {
		t.Fatal(err)
	}

	rows, err := repo.ListLogs(0, "", "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != 1 {
		t.Fatalf("expected id to restart from 1 after clear, got %+v", rows)
	}
}
