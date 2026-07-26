package repository

import (
	"strconv"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"lsdb-go/backend/internal/model"
)

type VisitStatRepository struct{ db *gorm.DB }

func NewVisitStatRepository(db *gorm.DB) *VisitStatRepository {
	return &VisitStatRepository{db: db}
}

// InsertLogs upserts visit events: one row per (user, kind, value, day) —
// a repeated visit on the same day only refreshes visited_at. Visit
// statistics are aggregated from these rows, so nothing is pruned.
func (r *VisitStatRepository) InsertLogs(logs []model.VisitLog) error {
	if len(logs) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "user_id"}, {Name: "kind"}, {Name: "value"}, {Name: "visited_date"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"visited_at": gorm.Expr("excluded.visited_at"),
		}),
	}).Create(&logs).Error
}

// VisitStatRow is one aggregated (kind, value) counter computed from
// visit_logs.
type VisitStatRow struct {
	Kind        string
	Value       string
	Count       int64
	LastVisitAt *string
}

// ListAggregated returns counters aggregated from visit_logs — over all users
// (userID 0) or for a single user, optionally only visits at or after from —
// most visited first.
func (r *VisitStatRepository) ListAggregated(userID int64, from string) ([]VisitStatRow, error) {
	query := r.db.Model(&model.VisitLog{}).
		Select("kind", "value", "COUNT(*) AS count", "MAX(visited_at) AS last_visit_at").
		Group("kind").Group("value").
		Order("count DESC, last_visit_at DESC")
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	if from != "" {
		query = query.Where("visited_at >= ?", from)
	}
	var stats []VisitStatRow
	err := query.Scan(&stats).Error
	return stats, err
}

// VisitLogRow is a visit event joined with the visiting user's name (nil when
// the user was deleted or the row predates per-user tracking).
type VisitLogRow struct {
	ID        int64
	UserID    int64
	Username  *string
	Kind      string
	Value     string
	VisitedAt string
}

// ListLogs returns a page of visit events, newest first, optionally filtered
// to one user, one kind, and/or visits at or after from.
func (r *VisitStatRepository) ListLogs(userID int64, kind, from string, limit, offset int) ([]VisitLogRow, error) {
	query := r.db.Table("visit_logs AS l").
		Select("l.id", "l.user_id", "u.username", "l.kind", "l.value", "l.visited_at").
		Joins("LEFT JOIN user u ON u.id = l.user_id").
		Order("l.visited_at DESC, l.id DESC").
		Limit(limit).
		Offset(offset)
	if userID > 0 {
		query = query.Where("l.user_id = ?", userID)
	}
	if kind != "" {
		query = query.Where("l.kind = ?", kind)
	}
	if from != "" {
		query = query.Where("l.visited_at >= ?", from)
	}
	var rows []VisitLogRow
	err := query.Scan(&rows).Error
	return rows, err
}

// CountLogs returns the number of visit events, optionally filtered to one
// user, one kind, and/or visits at or after from.
func (r *VisitStatRepository) CountLogs(userID int64, kind, from string) (int64, error) {
	query := r.db.Model(&model.VisitLog{})
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	if kind != "" {
		query = query.Where("kind = ?", kind)
	}
	if from != "" {
		query = query.Where("visited_at >= ?", from)
	}
	var total int64
	err := query.Count(&total).Error
	return total, err
}

// StatsUser is a user that has visit events recorded.
type StatsUser struct {
	ID       int64
	Username *string
}

// StatsUsers lists the distinct users present in visit_logs.
func (r *VisitStatRepository) StatsUsers() ([]StatsUser, error) {
	var users []StatsUser
	err := r.db.Table("visit_logs AS l").
		Select("DISTINCT l.user_id AS id", "u.username").
		Joins("LEFT JOIN user u ON u.id = l.user_id").
		Order("id").
		Scan(&users).Error
	return users, err
}

// ItemTitles resolves item IDs (as strings) to display titles for the stats
// view. Items that no longer exist are simply absent from the result.
func (r *VisitStatRepository) ItemTitles(ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	var rows []struct {
		ID    int64
		Title string
		Name  string
	}
	if err := r.db.Model(&model.Item{}).Select("id", "title", "name").
		Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	titles := make(map[string]string, len(rows))
	for _, row := range rows {
		title := row.Title
		if title == "" {
			title = row.Name
		}
		titles[strconv.FormatInt(row.ID, 10)] = title
	}
	return titles, nil
}

// Clear deletes visit events (and with them the statistics they feed). An
// empty before clears everything and resets the table's AUTOINCREMENT counter
// so ids restart from 1; otherwise only events strictly older than before are
// deleted and the counter is left alone (newer rows keep their ids).
func (r *VisitStatRepository) Clear(before string) error {
	if before != "" {
		return r.db.Exec("DELETE FROM visit_logs WHERE visited_at < ?", before).Error
	}
	if err := r.db.Exec("DELETE FROM visit_logs").Error; err != nil {
		return err
	}
	// The counter lives in sqlite_sequence, which only exists once an
	// AUTOINCREMENT table has ever inserted a row.
	var hasSeq int64
	if err := r.db.Raw(
		"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'sqlite_sequence'",
	).Scan(&hasSeq).Error; err != nil {
		return err
	}
	if hasSeq == 0 {
		return nil
	}
	return r.db.Exec("DELETE FROM sqlite_sequence WHERE name = 'visit_logs'").Error
}
