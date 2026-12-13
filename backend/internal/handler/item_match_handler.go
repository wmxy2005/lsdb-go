package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ItemMatchHandler struct{ matches *service.ItemMatchService }

func NewItemMatchHandler(matches *service.ItemMatchService) *ItemMatchHandler {
	return &ItemMatchHandler{matches: matches}
}
func (h *ItemMatchHandler) Scan(c *gin.Context) {
	data, err := h.matches.Scan(c.Request.Context())
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *ItemMatchHandler) FolderStats(c *gin.Context) {
	var input struct {
		Folder string `json:"folder"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.FailErr(c, service.ErrInvalidMatchRequest)
		return
	}
	data, err := h.matches.FolderStats(c.Request.Context(), input.Folder)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}
func (h *ItemMatchHandler) OpenFolder(c *gin.Context) {
	var input struct {
		Folder string `json:"folder"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	path, err := h.matches.OpenFolder(c.Request.Context(), input.Folder)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"path": path})
}
func (h *ItemMatchHandler) Import(c *gin.Context) {
	var input struct {
		Matches []repository.MatchPair `json:"matches"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	data, err := h.matches.Import(c.Request.Context(), input.Matches)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}
func (h *ItemMatchHandler) List(c *gin.Context) {
	page, err1 := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, err2 := strconv.Atoi(c.DefaultQuery("pageSize", "50"))
	if err1 != nil || err2 != nil || page < 1 || size < 1 || size > 200 {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	data, err := h.matches.List(c.Query("keyword"), page, size)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}
func matchOriginal(raw json.RawMessage) (repository.MatchSnapshot, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return repository.MatchSnapshot{}, service.ErrInvalidMatchRequest
	}
	if _, ok := fields["itemId"]; !ok {
		return repository.MatchSnapshot{}, service.ErrInvalidMatchRequest
	}
	if _, ok := fields["folder"]; !ok {
		return repository.MatchSnapshot{}, service.ErrInvalidMatchRequest
	}
	var snapshot repository.MatchSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return snapshot, service.ErrInvalidMatchRequest
	}
	return snapshot, nil
}
func (h *ItemMatchHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var input struct {
		ItemID   int64           `json:"itemId"`
		Folder   string          `json:"folder"`
		Original json.RawMessage `json:"original"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&input) != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	snapshot, err := matchOriginal(input.Original)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	data, err := h.matches.Update(id, input.ItemID, input.Folder, snapshot)
	if err != nil {
		response.FailErrNotFound(c, err, "match record not found")
		return
	}
	response.OK(c, data)
}
func (h *ItemMatchHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var input struct {
		Original json.RawMessage `json:"original"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&input) != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	snapshot, err := matchOriginal(input.Original)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	if err := h.matches.Delete(id, snapshot); err != nil {
		response.FailErrNotFound(c, err, "match record not found")
		return
	}
	response.OK(c, gin.H{"deleted": 1})
}

func (h *ItemMatchHandler) DeleteBatch(c *gin.Context) {
	var input struct {
		Records []struct {
			ID       int64           `json:"id"`
			Original json.RawMessage `json:"original"`
		} `json:"records"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.FailErr(c, service.ErrInvalidMatchRequest)
		return
	}
	records := make([]repository.MatchDeleteRecord, 0, len(input.Records))
	for _, record := range input.Records {
		original, err := matchOriginal(record.Original)
		if err != nil {
			response.FailErr(c, err)
			return
		}
		records = append(records, repository.MatchDeleteRecord{ID: record.ID, Original: original})
	}
	deleted, err := h.matches.DeleteBatch(records)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": deleted})
}
