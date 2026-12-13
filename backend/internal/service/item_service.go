package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

type ItemService struct {
	items       *repository.ItemRepository
	roles       *RoleService
	resources   *ResourceService
	videos      *MatchedVideoService
	avatarCache sync.Map // key: base\x00category\x00subcategory -> resolved avatar URL ("" = none)
}

func NewItemService(items *repository.ItemRepository, roles *RoleService, resources *ResourceService, videos *MatchedVideoService) *ItemService {
	return &ItemService{items: items, roles: roles, resources: resources, videos: videos}
}

func (s *ItemService) List(q model.ItemQuery) (map[string]any, error) {
	start := time.Now()
	res, err := s.items.List(q)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	for _, item := range res.Items {
		list = append(list, s.ItemMap(item, false))
	}
	roleList := []map[string]any{}
	if len(q.Keyword) > 0 || len(q.Tag) > 0 {
		roleList, err = s.roles.ListForTags(append(q.Tag, q.Keyword...))
		if err != nil {
			roleList = []map[string]any{}
		}
	}
	pages := int64(0)
	if res.Total > 0 {
		pages = (res.Total + int64(q.PageSize) - 1) / int64(q.PageSize)
	}
	title := strings.Join(q.Tag, " ")
	if title == "" {
		title = strings.Join(q.Keyword, " ")
	}
	return map[string]any{
		"base":        q.Base,
		"category":    q.Category,
		"subcategory": q.Subcategory,
		"keyword":     q.Keyword,
		"tag":         q.Tag,
		"dateFrom":    q.DateFrom,
		"dateTo":      q.DateTo,
		"matchMode":   q.MatchMode,
		"favi":        q.Favi,
		"matched":     q.Matched,
		"primary":     q.Primary,
		"type":        q.Type,
		"sort":        q.Sort,
		"page":        q.Page,
		"current":     q.Page,
		"pageSize":    q.PageSize,
		"pages":       pages,
		"total":       res.Total,
		"costTime":    float64(time.Since(start).Microseconds()) / 1_000_000,
		"roleList":    roleList,
		"title":       title,
		"message":     fmt.Sprintf("%d record(s), %d page(s)", res.Total, pages),
		"list":        list,
	}, nil
}

func (s *ItemService) Get(id string, userID int64) (map[string]any, error) {
	item, err := s.items.Get(id, userID)
	if err != nil {
		return nil, err
	}
	folders, err := s.items.MatchFolders(item.ID)
	if err != nil {
		return nil, err
	}
	videos, err := s.videos.listForFolders(item.ID, folders)
	if err != nil {
		return nil, err
	}
	data := s.ItemMap(item, true)
	data["videoList"] = videos
	data["matchFolders"] = folders
	data["isMatched"] = len(folders) > 0
	return data, nil
}

func (s *ItemService) Create(req model.ItemWrite, userID int64) (map[string]any, error) {
	if err := s.prepareMatchFolderStats(&req); err != nil {
		return nil, err
	}
	id, err := s.items.Create(req)
	if err != nil {
		return nil, err
	}
	return s.Get(fmt.Sprint(id), userID)
}

func (s *ItemService) Update(id string, req model.ItemWrite, userID int64) (map[string]any, error) {
	current, err := s.items.Get(id, userID)
	if err != nil {
		return nil, err
	}
	req.MatchFolders, err = req.MatchFolders.Normalize()
	if err != nil {
		return nil, err
	}
	if err := s.prepareMatchFolderStats(&req); err != nil {
		return nil, err
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		req.Name = &trimmed
	}
	if err := s.items.ValidateReference(req.ReferenceID, current.ID); err != nil {
		return nil, err
	}
	plan, err := s.planItemRename(current, req)
	if err != nil {
		return nil, err
	}
	if plan != nil {
		if err := plan.Apply(); err != nil {
			return nil, err
		}
		if err := s.items.Update(id, req); err != nil {
			_ = plan.Rollback()
			return nil, err
		}
	} else {
		if err := s.items.Update(id, req); err != nil {
			return nil, err
		}
	}
	return s.Get(id, userID)
}

// Delete removes the item and its resource folder. The DB row goes first so a
// failure there leaves everything intact; the folder removal is best-effort so a
// filesystem hiccup can't resurrect an already-deleted item. An empty name is
// skipped because it would resolve to a shared parent directory.
func (s *ItemService) Delete(id string, userID int64) error {
	item, err := s.items.Get(id, userID)
	if err != nil {
		return err
	}
	if err := s.items.Delete(id); err != nil {
		return err
	}
	if strings.TrimSpace(item.Name) != "" {
		if dir, derr := s.resources.ResolveDir(item.Base, item.Category, item.Subcategory, item.Name); derr == nil {
			_ = os.RemoveAll(dir)
		}
	}
	return nil
}

type itemRenamePlan struct {
	oldPath string
	newPath string
}

func (p *itemRenamePlan) Apply() error {
	return renameDirWithCaseSupport(p.oldPath, p.newPath)
}

func (p *itemRenamePlan) Rollback() error {
	return renameDirWithCaseSupport(p.newPath, p.oldPath)
}

func (s *ItemService) planItemRename(current model.Item, req model.ItemWrite) (*itemRenamePlan, error) {
	if req.Name == nil {
		return nil, nil
	}
	oldName := strings.TrimSpace(current.Name)
	newName := strings.TrimSpace(*req.Name)
	if newName == "" {
		return nil, ErrItemRenameInvalidName
	}
	if oldName == newName {
		return nil, nil
	}
	if oldName == "" {
		return nil, ErrItemRenameSourceMissing
	}
	oldPath, err := s.resources.ResolveDir(current.Base, current.Category, current.Subcategory, oldName)
	if err != nil {
		return nil, err
	}
	newPath, err := s.resources.ResolveDir(current.Base, current.Category, current.Subcategory, newName)
	if err != nil {
		return nil, err
	}
	oldInfo, err := os.Stat(oldPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrItemRenameSourceMissing
		}
		return nil, err
	}
	if !oldInfo.IsDir() {
		return nil, ErrItemRenameSourceMissing
	}
	caseOnly, err := samePathDifferentCase(oldPath, newPath)
	if err != nil {
		return nil, err
	}
	if targetInfo, err := os.Stat(newPath); err == nil {
		if !targetInfo.IsDir() || !caseOnly {
			return nil, ErrItemRenameTargetExists
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if caseOnly {
		tmpPath := caseOnlyRenameTempPath(newPath)
		if _, err := os.Stat(tmpPath); err == nil {
			return nil, ErrItemRenameTargetExists
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return &itemRenamePlan{oldPath: oldPath, newPath: newPath}, nil
}

func renameDirWithCaseSupport(oldPath, newPath string) error {
	caseOnly, err := samePathDifferentCase(oldPath, newPath)
	if err != nil {
		return err
	}
	if !caseOnly {
		return os.Rename(oldPath, newPath)
	}
	tmpPath := caseOnlyRenameTempPath(newPath)
	if err := os.Rename(oldPath, tmpPath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, newPath); err != nil {
		_ = os.Rename(tmpPath, oldPath)
		return err
	}
	return nil
}

func caseOnlyRenameTempPath(path string) string {
	return path + ".__lsdb_case_rename_tmp__"
}

func samePathDifferentCase(a, b string) (bool, error) {
	aAbs, err := filepath.Abs(a)
	if err != nil {
		return false, err
	}
	bAbs, err := filepath.Abs(b)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(aAbs, bAbs), nil
}

func (s *ItemService) ItemMap(item model.Item, detail bool) map[string]any {
	var referenceID *int64
	if item.IsPrimary == 0 {
		referenceID = &item.PrimaryID
	}
	m := map[string]any{
		"id":           item.ID,
		"base":         item.Base,
		"category":     item.Category,
		"subcategory":  item.Subcategory,
		"name":         item.Name,
		"created_at":   item.CreatedAt,
		"updated_at":   item.UpdatedAt,
		"title":        item.Title,
		"date":         item.Date,
		"thumbnail":    item.Thumbnail,
		"roll":         item.Roll,
		"trailer":      item.Trailer,
		"tag":          item.Tag,
		"tag2":         item.Tag2,
		"tag3":         item.Tag3,
		"extra":        item.Extra,
		"content":      item.Content,
		"images":       item.Images,
		"type":         item.Type,
		"favi":         item.Favi,
		"avatar":       avatar(item.Base),
		"avatarSrc":    s.avatarSrc(item),
		"tagList":      tagList(item),
		"isFavi":       item.Favi != nil,
		"isMatched":    item.IsMatched,
		"isPrimary":    item.IsPrimary,
		"primaryId":    item.PrimaryID,
		"reference_id": referenceID,
	}
	if item.Thumbnail != nil && *item.Thumbnail != "" {
		// m["thumbnailPath"] = filepath.Join(item.Base, item.Category, item.Subcategory, item.Name, *item.Thumbnail)
		w, h := s.resources.ImageSize(item.Base, item.Category, item.Subcategory, item.Name, *item.Thumbnail)
		m["thumbnailW"] = w
		m["thumbnailH"] = h
	} else {
		m["thumbnailPath"] = ""
		m["thumbnailW"] = 0
		m["thumbnailH"] = 0
	}
	if detail {
		imgList, videoThumbnail := s.detailImages(item)
		imgList1, imgList2 := splitImageLists(imgList)
		m["videoThumbnail"] = videoThumbnail
		m["imgList"] = imgList
		m["imgList1"] = imgList1
		m["imgList2"] = imgList2
		m["fileList"] = s.fileList(item)
	}
	return m
}

func (s *ItemService) avatarSrc(item model.Item) string {
	key := item.Base + "\x00" + item.Category + "\x00" + item.Subcategory
	if cached, ok := s.avatarCache.Load(key); ok {
		return cached.(string)
	}
	checks := []struct {
		base        string
		category    string
		subcategory string
	}{{base: item.Base, category: item.Category, subcategory: item.Subcategory}, {base: item.Base, category: item.Category}, {base: item.Base}}
	logos := []string{"logo.png", "logo.jpg", "logo.svg", "logo.ico"}
	for _, chk := range checks {
		for _, logo := range logos {
			path, err := s.resources.Resolve(chk.base, chk.category, chk.subcategory, "", logo)
			if err == nil && FileExists(path) {
				src := s.resources.URL(item.Base, chk.category, chk.subcategory, "", logo, false)
				s.avatarCache.Store(key, src)
				return src
			}
		}
	}
	s.avatarCache.Store(key, "")
	return ""
}

func (s *ItemService) imgList(item model.Item) []map[string]any {
	var out []map[string]any
	for i, img := range SplitFiles(item.Images) {
		w, h := s.resources.ImageSize(item.Base, item.Category, item.Subcategory, item.Name, img)
		out = append(out, map[string]any{"imgIndex": i, "value": img, "width": w, "height": h})
	}
	return out
}

func (s *ItemService) detailImages(item model.Item) ([]map[string]any, string) {
	videoThumbnail := ""
	if item.Thumbnail != nil {
		videoThumbnail = *item.Thumbnail
	}
	images := SplitFiles(item.Images)
	skipFirst := item.Trailer != nil && *item.Trailer != "" && len(images) > 0
	if skipFirst {
		videoThumbnail = images[0]
	}
	out := make([]map[string]any, 0, len(images))
	for i, img := range images {
		if skipFirst && i == 0 {
			continue
		}
		w, h := s.resources.ImageSize(item.Base, item.Category, item.Subcategory, item.Name, img)
		out = append(out, map[string]any{"imgIndex": i, "value": img, "width": w, "height": h})
	}
	return out, videoThumbnail
}

func splitImageLists(images []map[string]any) ([]map[string]any, []map[string]any) {
	var wide []map[string]any
	var narrow []map[string]any
	for _, img := range images {
		width, _ := img["width"].(int)
		if width >= 200 {
			wide = append(wide, img)
		} else {
			narrow = append(narrow, img)
		}
	}
	return wide, narrow
}

func avatar(base string) string {
	base = strings.ToUpper(strings.TrimSpace(base))
	if len(base) > 3 {
		return base[:3]
	}
	return base
}

func tagList(item model.Item) []map[string]any {
	out := []map[string]any{}
	if item.Base != "" {
		out = append(out, map[string]any{"type": "base", "tagIndex": 0, "value": item.Base})
	}
	if item.Category != "" {
		out = append(out, map[string]any{"type": "category", "tagIndex": 0, "value": item.Category})
	}
	if item.Subcategory != "" {
		out = append(out, map[string]any{"type": "subcategory", "tagIndex": 0, "value": item.Subcategory})
	}
	for _, group := range []struct{ typ, val string }{{"tag", item.Tag}, {"tag2", item.Tag2}, {"tag3", item.Tag3}} {
		for i, v := range SplitTags(group.val) {
			out = append(out, map[string]any{"type": group.typ, "tagIndex": i + 1, "value": v})
		}
	}
	return out
}

func (s *ItemService) fileList(item model.Item) []map[string]any {
	var out []map[string]any
	seen := map[string]bool{}
	if item.Thumbnail != nil && *item.Thumbnail != "" {
		out = append(out, map[string]any{"type": "thumbnail", "value": *item.Thumbnail})
		seen[*item.Thumbnail] = true
	}
	for _, img := range SplitFiles(item.Images) {
		if !seen[img] {
			out = append(out, map[string]any{"type": "image", "value": img})
			seen[img] = true
		}
	}
	for _, f := range []*string{item.Roll, item.Trailer} {
		if f != nil && *f != "" && !seen[*f] {
			out = append(out, map[string]any{"type": "file", "thumbUrl": "/video.svg", "value": *f})
			seen[*f] = true
		}
	}
	return s.addFolderMediaFiles(item, out, seen)
}

func (s *ItemService) addFolderMediaFiles(item model.Item, out []map[string]any, seen map[string]bool) []map[string]any {
	folderFile, err := s.resources.Resolve(item.Base, item.Category, item.Subcategory, item.Name, ".folder")
	if err != nil {
		return out
	}
	entries, err := os.ReadDir(filepath.Dir(folderFile))
	if err != nil {
		return out
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		mediaType := mediaFileType(name)
		if mediaType == "" || seen[name] {
			continue
		}
		file := map[string]any{"type": "file", "value": name}
		if mediaType == "video" {
			file["thumbUrl"] = "/video.svg"
		}
		out = append(out, file)
		seen[name] = true
	}
	return out
}

func mediaFileType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg":
		return "image"
	case ".mp4", ".webm", ".mov", ".mkv", ".avi", ".m4v", ".wmv", ".flv", ".mpg", ".mpeg", ".ts", ".mts", ".m2ts", ".ogv", ".3gp":
		return "video"
	default:
		return ""
	}
}

func SplitTags(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(v, ";") {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			out = append(out, p)
			seen[p] = true
		}
	}
	return out
}

func SplitFiles(v string) []string {
	return SplitTags(v)
}
