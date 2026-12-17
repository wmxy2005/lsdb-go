package model

import (
	"encoding/json"
	"errors"
	"strings"
)

type User struct {
	ID           int64   `gorm:"column:id;primaryKey;autoIncrement;not null"`
	Username     string  `gorm:"column:username;uniqueIndex;not null"`
	PasswordHash string  `gorm:"column:password_hash;not null"`
	CreatedAt    *string `gorm:"column:created_at"`
	UpdatedAt    *string `gorm:"column:updated_at"`
}

func (User) TableName() string { return "user" }

type Item struct {
	ID          int64   `json:"id"          gorm:"column:id;primaryKey"`
	Base        string  `json:"base"         gorm:"column:base;index:idx_items_base_date,priority:1"`
	Category    string  `json:"category"     gorm:"column:category;index"`
	Subcategory string  `json:"subcategory"  gorm:"column:subcategory;index"`
	Name        string  `json:"name"         gorm:"column:name"`
	CreatedAt   *string `json:"created_at"   gorm:"column:created_at;default:(CURRENT_TIMESTAMP)"`
	UpdatedAt   *string `json:"updated_at"   gorm:"column:updated_at;default:(CURRENT_TIMESTAMP)"`
	Title       string  `json:"title"        gorm:"column:title"`
	Date        *string `json:"date"         gorm:"column:date;index:idx_items_base_date,priority:2;index"`
	Thumbnail   *string `json:"thumbnail"    gorm:"column:thumbnail"`
	Roll        *string `json:"roll"         gorm:"column:roll"`
	Trailer     *string `json:"trailer"      gorm:"column:trailer"`
	Tag         string  `json:"tag"          gorm:"column:tag"`
	Tag2        string  `json:"tag2"         gorm:"column:tag2"`
	Tag3        string  `json:"tag3"         gorm:"column:tag3"`
	Extra       *string `json:"extra"        gorm:"column:extra"`
	Content     string  `json:"content"      gorm:"column:content"`
	Images      string  `json:"images"       gorm:"column:images"`
	Type        *int64  `json:"type"         gorm:"column:type;index"`
	IsPrimary   int64   `json:"isPrimary"    gorm:"column:is_primary;->;-:migration"`
	PrimaryID   int64   `json:"primaryId"    gorm:"column:primary_id;->;-:migration"`
	Favi        *int64  `json:"favi"         gorm:"column:favi;->;<-:false"`
	IsMatched   bool    `json:"isMatched"    gorm:"column:is_matched;->;-:migration"`
}

func (Item) TableName() string { return "items" }

type Role struct {
	ID     int64   `json:"id"     gorm:"column:id;primaryKey"`
	Date   *string `json:"date"   gorm:"column:date"`
	Title  string  `json:"title"  gorm:"column:title"`
	Name   string  `json:"name"   gorm:"column:name"`
	Images string  `json:"images" gorm:"column:images"`
	Remark string  `json:"remark" gorm:"column:remark"`
	Base   string  `json:"base"   gorm:"column:base"`
}

func (Role) TableName() string { return "role" }

type Itemfavi struct {
	ID        int64   `gorm:"column:id;primaryKey;autoIncrement;not null"`
	UserID    int64   `gorm:"column:user_id;uniqueIndex:idx_itemfavi_user_item"`
	ItemID    int64   `gorm:"column:item_id;uniqueIndex:idx_itemfavi_user_item"`
	CreatedAt *string `gorm:"column:created_at;default:(CURRENT_TIMESTAMP)"`
	UpdatedAt *string `gorm:"column:updated_at;default:(CURRENT_TIMESTAMP)"`
	Expired   int64   `gorm:"column:expired"`
}

func (Itemfavi) TableName() string { return "itemfavi" }

// Setting is a generic key/value store row. Used for server-owned config such
// as the resource base / type lists (stored as JSON strings under fixed keys).
type Setting struct {
	Key       string  `gorm:"column:key;primaryKey"`
	Value     string  `gorm:"column:value"`
	UpdatedAt *string `gorm:"column:updated_at"`
}

func (Setting) TableName() string { return "settings" }

// CmdSchedule is a persisted one-shot, cron, or backend startup command.
type CmdSchedule struct {
	ID                   int64         `gorm:"column:id;primaryKey;autoIncrement;not null" json:"id"`
	Name                 string        `gorm:"column:name;not null" json:"name"`
	Description          string        `gorm:"column:description;default:''" json:"description"`
	Enabled              bool          `gorm:"column:enabled;not null;default:true" json:"enabled"`
	NotifyEnabled        bool          `gorm:"column:notify_enabled;not null;default:false" json:"notifyEnabled"`
	Kind                 string        `gorm:"column:kind;not null" json:"kind"` // once | cron | startup
	IntervalHours        int           `gorm:"column:interval_hours;not null;default:0" json:"intervalHours"`
	RunAt                string        `gorm:"column:run_at;default:''" json:"runAt"`
	CronExpr             string        `gorm:"column:cron_expr;default:''" json:"cronExpr"`
	Path                 string        `gorm:"column:path;default:''" json:"path"`
	Base                 string        `gorm:"column:base;default:''" json:"base"`
	Category             string        `gorm:"column:category;default:''" json:"category"`
	Item                 string        `gorm:"column:item;default:''" json:"item"`
	ExtraArgs            []CmdExtraArg `gorm:"column:extra_args;serializer:json;not null" json:"extraArgs"`
	OnceDone             bool          `gorm:"column:once_done;not null;default:false" json:"onceDone"`
	LastRunAt            string        `gorm:"column:last_run_at;default:''" json:"lastRunAt"`
	LastStatus           string        `gorm:"column:last_status;default:''" json:"lastStatus"`
	LastMessage          string        `gorm:"column:last_message;default:''" json:"lastMessage"`
	LastProcessID        string        `gorm:"column:last_process_id;default:''" json:"-"`
	LastStartedAt        string        `gorm:"column:last_started_at;default:''" json:"lastStartedAt"`
	LastOutput           string        `gorm:"column:last_output;default:''" json:"-"`
	ActiveProcessID      string        `gorm:"column:active_process_id;not null;default:''" json:"-"`
	LastAttemptStartedAt string        `gorm:"column:last_attempt_started_at;not null;default:''" json:"-"`
	Running              bool          `gorm:"-" json:"running"`
	ProcessID            string        `gorm:"-" json:"processId"`
	CreatedAt            string        `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt            string        `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (CmdSchedule) TableName() string { return "cmd_schedules" }

// CmdExtraArg is a free-form script flag passed to scheduled (or other) commands.
type CmdExtraArg struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// VisitLog is one visit event per (user, kind, value) per day: repeated
// visits on the same day only refresh visited_at (upsert via
// idx_visit_logs_unique_day). kind is one of "keyword" | "base" | "category"
// | "subcategory" | "tag" | "item"; for the item kind, value is the item ID
// as a string. Aggregated visit statistics are computed from this table:
// idx_visit_logs_user_kind_time serves the per-user log filters, and
// idx_visit_logs_kind_value covers the all-user aggregation.
type VisitLog struct {
	ID          int64  `gorm:"column:id;primaryKey;autoIncrement;not null"`
	UserID      int64  `gorm:"column:user_id;not null;default:0;index:idx_visit_logs_user_kind_time,priority:1;uniqueIndex:idx_visit_logs_unique_day,priority:1"`
	Kind        string `gorm:"column:kind;not null;index:idx_visit_logs_user_kind_time,priority:2;index:idx_visit_logs_kind_value,priority:1;uniqueIndex:idx_visit_logs_unique_day,priority:2"`
	Value       string `gorm:"column:value;not null;index:idx_visit_logs_kind_value,priority:2;uniqueIndex:idx_visit_logs_unique_day,priority:3"`
	VisitedAt   string `gorm:"column:visited_at;not null;index:idx_visit_logs_user_kind_time,priority:3;index:idx_visit_logs_kind_value,priority:3"`
	VisitedDate string `gorm:"column:visited_date;not null;default:'';uniqueIndex:idx_visit_logs_unique_day,priority:4"`
}

func (VisitLog) TableName() string { return "visit_logs" }

type ItemWrite struct {
	MatchFolders     MatchFoldersField              `json:"matchFolders"`
	MatchFolderStats map[string]MatchFolderMetadata `json:"-"`
	ReferenceID      ReferenceField                 `json:"reference_id"`
	Base             *string                        `json:"base"`
	Category         *string                        `json:"category"`
	Subcategory      *string                        `json:"subcategory"`
	Name             *string                        `json:"name"`
	Title            *string                        `json:"title"`
	Date             *string                        `json:"date"`
	Thumbnail        *string                        `json:"thumbnail"`
	Roll             *string                        `json:"roll"`
	Trailer          *string                        `json:"trailer"`
	Tag              *ListField                     `json:"tag"`
	Tag2             *ListField                     `json:"tag2"`
	Tag3             *ListField                     `json:"tag3"`
	Tags             *ListField                     `json:"tags"`
	Tags2            *ListField                     `json:"tags2"`
	Tags3            *ListField                     `json:"tags3"`
	Extra            *string                        `json:"extra"`
	Content          *string                        `json:"content"`
	Images           *ListField                     `json:"images"`
	Type             *int64                         `json:"type"`
}

var ErrInvalidReferenceID = errors.New("reference_id must be a positive integer or null")
var ErrLegacyReferenceID = errors.New("referenceId is no longer supported; use reference_id")

func (w *ItemWrite) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name := range fields {
		if strings.EqualFold(name, "referenceId") {
			return ErrLegacyReferenceID
		}
	}
	type plainItemWrite ItemWrite
	return json.Unmarshal(data, (*plainItemWrite)(w))
}

// ReferenceField distinguishes an omitted association from an explicit removal.
type ReferenceField struct {
	Present bool
	Value   *int64
}

func (f *ReferenceField) UnmarshalJSON(data []byte) error {
	var value *int64
	if err := json.Unmarshal(data, &value); err != nil {
		return ErrInvalidReferenceID
	}
	if value != nil && *value <= 0 {
		return ErrInvalidReferenceID
	}
	f.Present, f.Value = true, value
	return nil
}

type ListField struct {
	Values []string
}

func (f *ListField) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		f.Values = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		f.Values = splitListValues(s)
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	values := make([]string, 0, len(raw))
	for _, item := range raw {
		var itemString string
		if err := json.Unmarshal(item, &itemString); err == nil {
			values = append(values, itemString)
			continue
		}
		var itemObject map[string]any
		if err := json.Unmarshal(item, &itemObject); err != nil {
			return err
		}
		for _, key := range []string{"value", "name"} {
			if v, ok := itemObject[key].(string); ok {
				values = append(values, v)
				break
			}
		}
	}
	f.Values = cleanListValues(values)
	return nil
}

func (f *ListField) Join() string {
	if f == nil {
		return ""
	}
	return strings.Join(cleanListValues(f.Values), ";")
}

func (f *ListField) JoinWrapped() string {
	if f == nil {
		return ""
	}
	values := cleanListValues(f.Values)
	if len(values) == 0 {
		return ""
	}
	return ";" + strings.Join(values, ";") + ";"
}

func (w ItemWrite) TagValue() *string {
	return joinedWrapped(w.Tags, w.Tag)
}

func (w ItemWrite) Tag2Value() *string {
	return joinedWrapped(w.Tags2, w.Tag2)
}

func (w ItemWrite) Tag3Value() *string {
	return joinedWrapped(w.Tags3, w.Tag3)
}

func (w ItemWrite) ImagesValue() *string {
	if w.Images == nil {
		return nil
	}
	v := w.Images.Join()
	return &v
}

func joinedWrapped(fields ...*ListField) *string {
	for _, field := range fields {
		if field != nil {
			v := field.JoinWrapped()
			return &v
		}
	}
	return nil
}

func splitListValues(v string) []string {
	return cleanListValues(strings.Split(v, ";"))
}

func cleanListValues(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

type ItemQuery struct {
	UserID      int64
	Base        string
	Category    []string
	Subcategory []string
	Keyword     []string
	Tag         []string
	DateFrom    string
	DateTo      string
	MatchMode   string
	Favi        bool
	Matched     bool
	Primary     bool
	Type        string
	Sort        string
	Page        int
	PageSize    int
}

type ItemListResult struct {
	Items []Item
	Total int64
}
