package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type StatsHandler struct {
	stats *service.StatsService
}

func NewStatsHandler(stats *service.StatsService) *StatsHandler {
	return &StatsHandler{stats: stats}
}

// statsUserID parses the optional userId query param; 0 means all users.
func statsUserID(c *gin.Context) int64 {
	id, err := strconv.ParseInt(c.Query("userId"), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

func (h *StatsHandler) ListVisits(c *gin.Context) {
	limit := positiveInt(c.DefaultQuery("limit", "50"), 50)
	data, err := h.stats.VisitStats(statsUserID(c), c.Query("range"), limit)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *StatsHandler) ListLogs(c *gin.Context) {
	page := positiveInt(c.DefaultQuery("page", "1"), 1)
	pageSize := positiveInt(c.DefaultQuery("pageSize", "20"), 20)
	data, err := h.stats.VisitLogs(statsUserID(c), c.Query("kind"), c.Query("range"), page, pageSize)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *StatsHandler) ClearVisits(c *gin.Context) {
	if err := h.stats.ClearVisitStats(c.Query("before")); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, "cleared")
}
