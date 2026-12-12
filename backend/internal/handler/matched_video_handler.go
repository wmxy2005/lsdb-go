package handler

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type MatchedVideoHandler struct{ videos *service.MatchedVideoService }

func NewMatchedVideoHandler(videos *service.MatchedVideoService) *MatchedVideoHandler {
	return &MatchedVideoHandler{videos: videos}
}

func (h *MatchedVideoHandler) Get(c *gin.Context) {
	itemID, itemErr := strconv.ParseInt(c.Query("itemId"), 10, 64)
	root, rootErr := strconv.Atoi(c.Query("root"))
	if itemErr != nil || rootErr != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid matched video path")
		return
	}
	path, err := h.videos.Resolve(itemID, root, c.Query("folder"), c.Query("filename"))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidMatchedVideoPath):
			response.Fail(c, http.StatusBadRequest, 400, "invalid matched video path")
		case errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
			response.Fail(c, http.StatusNotFound, 404, "matched video not found")
		default:
			response.Fail(c, http.StatusInternalServerError, 500, "unable to read matched video")
		}
		return
	}
	c.Header("Cache-Control", "private, no-cache")
	http.ServeFile(c.Writer, c.Request, path)
}
