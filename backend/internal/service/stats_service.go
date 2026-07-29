package service

import (
	"log"
	"strconv"
	"time"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

const (
	VisitKindKeyword     = "keyword"
	VisitKindBase        = "base"
	VisitKindCategory    = "category"
	VisitKindSubcategory = "subcategory"
	VisitKindTag         = "tag"
	VisitKindItem        = "item"
)

var visitKinds = []string{
	VisitKindKeyword,
	VisitKindBase,
	VisitKindCategory,
	VisitKindSubcategory,
	VisitKindTag,
	VisitKindItem,
}

// maxVisitValueLen bounds stored values so arbitrary long keywords cannot
// bloat the table.
const maxVisitValueLen = 256

func isVisitKind(kind string) bool {
	for _, k := range visitKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// visitRangeFrom maps a preset range id to the inclusive lower bound in
// server-local time; unknown ids mean no filter.
func visitRangeFrom(rangeID string) string {
	now := time.Now()
	switch rangeID {
	case "today":
		return now.Format("2006-01-02") + " 00:00:00"
	case "7d":
		return now.AddDate(0, 0, -7).Format("2006-01-02 15:04:05")
	case "30d":
		return now.AddDate(0, 0, -30).Format("2006-01-02 15:04:05")
	case "90d":
		return now.AddDate(0, 0, -90).Format("2006-01-02 15:04:05")
	case "6m":
		return now.AddDate(0, -6, 0).Format("2006-01-02 15:04:05")
	case "1y":
		return now.AddDate(-1, 0, 0).Format("2006-01-02 15:04:05")
	default:
		return ""
	}
}

type StatsService struct {
	visits *repository.VisitStatRepository
}

func NewStatsService(visits *repository.VisitStatRepository) *StatsService {
	return &StatsService{visits: visits}
}

type VisitStatEntry struct {
	Value       string  `json:"value"`
	Label       *string `json:"label,omitempty"`
	Count       int64   `json:"count"`
	LastVisitAt *string `json:"lastVisitAt"`
}

type VisitStatUser struct {
	ID       int64   `json:"id"`
	Username *string `json:"username"`
}

type VisitStatsResult struct {
	Kinds map[string][]VisitStatEntry `json:"kinds"`
	Users []VisitStatUser             `json:"users"`
}

type VisitLogEntry struct {
	VisitedAt string  `json:"visitedAt"`
	UserID    int64   `json:"userId"`
	Username  *string `json:"username"`
	Kind      string  `json:"kind"`
	Value     string  `json:"value"`
	Label     *string `json:"label,omitempty"`
}

type VisitLogsResult struct {
	List     []VisitLogEntry `json:"list"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
	Pages    int64           `json:"pages"`
}

// RecordListQuery counts one visit for every filter value of an items-list
// query, attributed to the querying user. Meant to run in a goroutine off the
// request path: a query with no filter values is a no-op and failures are
// only logged.
func (s *StatsService) RecordListQuery(q model.ItemQuery) {
	now := time.Now()
	visitedAt := now.Format("2006-01-02 15:04:05")
	visitedDate := now.Format("2006-01-02")
	var logs []model.VisitLog
	add := func(kind string, values []string) {
		for _, v := range values {
			if v == "" {
				continue
			}
			if len(v) > maxVisitValueLen {
				v = v[:maxVisitValueLen]
			}
			logs = append(logs, model.VisitLog{
				UserID: q.UserID, Kind: kind, Value: v,
				VisitedAt: visitedAt, VisitedDate: visitedDate,
			})
		}
	}
	add(VisitKindKeyword, q.Keyword)
	add(VisitKindBase, []string{q.Base})
	add(VisitKindCategory, q.Category)
	add(VisitKindSubcategory, q.Subcategory)
	add(VisitKindTag, q.Tag)
	s.record(logs)
}

// RecordItemVisit counts one visit of an item detail page for the given user.
// Meant to run in a goroutine off the request path; failures are only logged.
func (s *StatsService) RecordItemVisit(itemID, userID int64) {
	now := time.Now()
	s.record([]model.VisitLog{{
		UserID:      userID,
		Kind:        VisitKindItem,
		Value:       strconv.FormatInt(itemID, 10),
		VisitedAt:   now.Format("2006-01-02 15:04:05"),
		VisitedDate: now.Format("2006-01-02"),
	}})
}

func (s *StatsService) record(logs []model.VisitLog) {
	if len(logs) == 0 {
		return
	}
	if err := s.visits.InsertLogs(logs); err != nil {
		log.Printf("stats: insert visit logs: %v", err)
	}
}

// VisitStats returns counters grouped by kind — summed over all users when
// userID is 0, or for a single user, optionally limited to a preset time
// range — plus the list of users that have any visit events (for the stats
// page user selector; not time-filtered). Every kind key is always present;
// at most limit entries per kind, most visited first. Item entries carry the
// item title as Label (nil when the item was deleted).
func (s *StatsService) VisitStats(userID int64, rangeID string, limit int) (*VisitStatsResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	stats, err := s.visits.ListAggregated(userID, visitRangeFrom(rangeID))
	if err != nil {
		return nil, err
	}
	kinds := make(map[string][]VisitStatEntry, len(visitKinds))
	for _, kind := range visitKinds {
		kinds[kind] = []VisitStatEntry{}
	}
	for _, stat := range stats {
		entries, ok := kinds[stat.Kind]
		if !ok || len(entries) >= limit {
			continue
		}
		kinds[stat.Kind] = append(entries, VisitStatEntry{
			Value:       stat.Value,
			Count:       stat.Count,
			LastVisitAt: stat.LastVisitAt,
		})
	}
	if err := s.fillItemLabels(kinds[VisitKindItem]); err != nil {
		return nil, err
	}
	statsUsers, err := s.visits.StatsUsers()
	if err != nil {
		return nil, err
	}
	users := make([]VisitStatUser, 0, len(statsUsers))
	for _, u := range statsUsers {
		users = append(users, VisitStatUser{ID: u.ID, Username: u.Username})
	}
	return &VisitStatsResult{Kinds: kinds, Users: users}, nil
}

// VisitLogs returns one page of raw visit events (all users when userID is
// 0), newest first, optionally filtered to one kind (unknown kinds mean no
// filter) and/or a preset time range. Item entries carry the item title as
// Label.
func (s *StatsService) VisitLogs(userID int64, kind, rangeID string, page, pageSize int) (*VisitLogsResult, error) {
	if !isVisitKind(kind) {
		kind = ""
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	from := visitRangeFrom(rangeID)
	total, err := s.visits.CountLogs(userID, kind, from)
	if err != nil {
		return nil, err
	}
	rows, err := s.visits.ListLogs(userID, kind, from, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	entries := make([]VisitLogEntry, 0, len(rows))
	itemIDs := make([]string, 0)
	for _, row := range rows {
		entries = append(entries, VisitLogEntry{
			VisitedAt: row.VisitedAt,
			UserID:    row.UserID,
			Username:  row.Username,
			Kind:      row.Kind,
			Value:     row.Value,
		})
		if row.Kind == VisitKindItem {
			itemIDs = append(itemIDs, row.Value)
		}
	}
	if len(itemIDs) > 0 {
		titles, err := s.visits.ItemTitles(itemIDs)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if entries[i].Kind != VisitKindItem {
				continue
			}
			if title, ok := titles[entries[i].Value]; ok {
				label := title
				entries[i].Label = &label
			}
		}
	}
	pages := int64(0)
	if total > 0 {
		pages = (total + int64(pageSize) - 1) / int64(pageSize)
	}
	return &VisitLogsResult{
		List:     entries,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	}, nil
}

func (s *StatsService) fillItemLabels(entries []VisitStatEntry) error {
	if len(entries) == 0 {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.Value)
	}
	titles, err := s.visits.ItemTitles(ids)
	if err != nil {
		return err
	}
	for i := range entries {
		if title, ok := titles[entries[i].Value]; ok {
			label := title
			entries[i].Label = &label
		}
	}
	return nil
}

// ClearVisitStats deletes visit events: before "6m"/"1y" keeps records newer
// than half a year / a year; any other value (including empty) clears
// everything.
func (s *StatsService) ClearVisitStats(before string) error {
	cutoff := ""
	switch before {
	case "6m":
		cutoff = time.Now().AddDate(0, -6, 0).Format("2006-01-02 15:04:05")
	case "1y":
		cutoff = time.Now().AddDate(-1, 0, 0).Format("2006-01-02 15:04:05")
	}
	return s.visits.Clear(cutoff)
}
