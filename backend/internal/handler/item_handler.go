package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"lsdb-go/backend/internal/middleware"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ItemHandler struct {
	items     *service.ItemService
	favorites *service.FavoriteService
	stats     *service.StatsService
}

func NewItemHandler(items *service.ItemService, favorites *service.FavoriteService, stats *service.StatsService) *ItemHandler {
	return &ItemHandler{items: items, favorites: favorites, stats: stats}
}

func (h *ItemHandler) List(c *gin.Context) {
	q := itemQuery(c)
	data, err := h.items.List(q)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	if h.trackVisit(c) {
		go h.stats.RecordListQuery(q)
	}
	response.OK(c, data)
}

func (h *ItemHandler) Get(c *gin.Context) {
	data, err := h.items.Get(c.Param("id"), middleware.CurrentUserID(c))
	if err != nil {
		response.FailErrNotFound(c, err, "item not found")
		return
	}
	if id, parseErr := strconv.ParseInt(c.Param("id"), 10, 64); parseErr == nil && h.trackVisit(c) {
		go h.stats.RecordItemVisit(id, middleware.CurrentUserID(c))
	}
	response.OK(c, data)
}

// trackVisit reports whether this request should count toward visit stats:
// clients mark uncounted requests (command-menu previews, refetches after
// edits, pagination on unchanged filters) with noTrack=1.
func (h *ItemHandler) trackVisit(c *gin.Context) bool {
	return c.Query("noTrack") == ""
}

func (h *ItemHandler) Create(c *gin.Context) {
	var req model.ItemWrite
	if err := c.ShouldBindJSON(&req); err != nil {
		if errors.Is(err, model.ErrInvalidMatchFolders) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrInvalidMatchFolders.Error())
			return
		}
		if errors.Is(err, model.ErrLegacyReferenceID) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrLegacyReferenceID.Error())
			return
		}
		if errors.Is(err, model.ErrInvalidReferenceID) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrInvalidReferenceID.Error())
			return
		}
		response.Fail(c, http.StatusBadRequest, 400, "invalid request")
		return
	}
	data, err := h.items.Create(req, middleware.CurrentUserID(c))
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *ItemHandler) Update(c *gin.Context) {
	var req model.ItemWrite
	if err := c.ShouldBindJSON(&req); err != nil {
		if errors.Is(err, model.ErrInvalidMatchFolders) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrInvalidMatchFolders.Error())
			return
		}
		if errors.Is(err, model.ErrLegacyReferenceID) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrLegacyReferenceID.Error())
			return
		}
		if errors.Is(err, model.ErrInvalidReferenceID) {
			response.Fail(c, http.StatusBadRequest, 400, model.ErrInvalidReferenceID.Error())
			return
		}
		response.Fail(c, http.StatusBadRequest, 400, "invalid request")
		return
	}
	data, err := h.items.Update(c.Param("id"), req, middleware.CurrentUserID(c))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, http.StatusBadRequest, 400, "no fields to update")
			return
		}
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *ItemHandler) Delete(c *gin.Context) {
	if err := h.items.Delete(c.Param("id"), middleware.CurrentUserID(c)); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.FailErrNotFound(c, err, "item not found")
			return
		}
		response.FailErr(c, err)
		return
	}
	response.OK(c, "deleted")
}

func (h *ItemHandler) Favorites(c *gin.Context) {
	c.Request.URL.RawQuery = mergeQuery(c.Request.URL.RawQuery, "favi=true")
	h.List(c)
}

func (h *ItemHandler) AddFavorite(c *gin.Context) {
	itemID := c.Param("id")
	if err := h.favorites.Add(middleware.CurrentUserID(c), itemID); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"item_id": itemID, "isFavi": true})
}

func (h *ItemHandler) RemoveFavorite(c *gin.Context) {
	itemID := c.Param("id")
	if err := h.favorites.Remove(middleware.CurrentUserID(c), itemID); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"item_id": itemID, "isFavi": false})
}

func itemQuery(c *gin.Context) model.ItemQuery {
	pageSize := positiveInt(c.DefaultQuery("pageSize", "20"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	page := c.DefaultQuery("page", c.DefaultQuery("current", "1"))
	return model.ItemQuery{
		UserID:      middleware.CurrentUserID(c),
		Base:        c.Query("base"),
		Category:    splitQueryValues(c.QueryArray("category"), c.Query("category")),
		Subcategory: splitQueryValues(c.QueryArray("subcategory"), c.Query("subcategory")),
		Keyword:     splitQueryValues(c.QueryArray("keyword"), c.Query("keyword")),
		Tag:         splitQueryValues(c.QueryArray("tag"), c.Query("tag")),
		DateFrom:    c.Query("dateFrom"),
		DateTo:      c.Query("dateTo"),
		MatchMode:   c.Query("matchMode"),
		Favi:        parseBool(c.Query("favi")),
		Matched:     parseBool(c.Query("matched")),
		Primary:     parseBool(c.DefaultQuery("primary", "true")),
		Type:        c.Query("type"),
		Sort:        c.Query("sort"),
		Page:        positiveInt(page, 1),
		PageSize:    pageSize,
	}
}

func splitQueryValues(values []string, single string) []string {
	all := append([]string{}, values...)
	if single != "" && len(values) == 0 {
		all = append(all, single)
	}
	var out []string
	seen := map[string]bool{}
	for _, v := range all {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' }) {
			part = strings.TrimSpace(part)
			if part != "" && !seen[part] {
				out = append(out, part)
				seen[part] = true
			}
		}
	}
	return out
}

func positiveInt(v string, fallback int) int {
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func mergeQuery(raw, add string) string {
	if raw == "" {
		return add
	}
	return raw + "&" + add
}
