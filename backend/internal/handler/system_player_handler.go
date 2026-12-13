package handler

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"lsdb-go/backend/internal/middleware"
	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type SystemPlayerHandler struct{ player *service.SystemPlayerService }

func NewSystemPlayerHandler(player *service.SystemPlayerService) *SystemPlayerHandler {
	return &SystemPlayerHandler{player: player}
}

func (h *SystemPlayerHandler) Availability(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	response.OK(c, gin.H{"available": h.player.Available(c.Request)})
}

func (h *SystemPlayerHandler) Play(c *gin.Context) {
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var input service.SystemPlayRequest
	if err != nil || itemID <= 0 || c.ShouldBindJSON(&input) != nil {
		response.Fail(c, http.StatusBadRequest, 400, service.ErrInvalidSystemVideo.Error())
		return
	}
	err = h.player.Play(c.Request, itemID, middleware.CurrentUserID(c), input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSystemPlayerNotLocal):
			response.Fail(c, http.StatusForbidden, 403, err.Error())
		case errors.Is(err, service.ErrSystemPlayerUnavailable):
			response.Fail(c, http.StatusBadRequest, 400, err.Error())
		case errors.Is(err, service.ErrInvalidSystemVideo), errors.Is(err, service.ErrInvalidMatchedVideoPath):
			response.Fail(c, http.StatusBadRequest, 400, service.ErrInvalidSystemVideo.Error())
		case errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission), errors.Is(err, gorm.ErrRecordNotFound):
			response.Fail(c, http.StatusNotFound, 404, "system video not found")
		default:
			response.Fail(c, http.StatusInternalServerError, 500, "unable to start system player")
		}
		return
	}
	response.OK(c, gin.H{"started": true})
}
