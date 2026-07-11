package handler

import (
	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ConfigHandler struct{ config *service.ConfigService }

func NewConfigHandler(config *service.ConfigService) *ConfigHandler {
	return &ConfigHandler{config: config}
}

func (h *ConfigHandler) Get(c *gin.Context) {
	data, err := h.config.Get()
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}
