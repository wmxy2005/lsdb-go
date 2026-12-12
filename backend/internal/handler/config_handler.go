package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ConfigHandler struct{ config *service.ConfigService }

func NewConfigHandler(config *service.ConfigService) *ConfigHandler {
	return &ConfigHandler{config: config}
}

func (h *ConfigHandler) GetItemsMatch(c *gin.Context) {
	paths, err := h.config.ItemsMatchPaths()
	if err != nil {
		response.FailErr(c, err)
		return
	}
	if paths == nil {
		paths = []string{}
	}
	response.OK(c, gin.H{"paths": paths})
}
func (h *ConfigHandler) SaveItemsMatch(c *gin.Context) {
	var input struct {
		Paths []string `json:"paths"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid match request")
		return
	}
	paths, err := h.config.SaveItemsMatchPaths(input.Paths)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"paths": paths})
}

func (h *ConfigHandler) Get(c *gin.Context) {
	data, err := h.config.Get()
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}
