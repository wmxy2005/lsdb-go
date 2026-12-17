package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ScheduleHandler struct {
	schedules *service.ScheduleService
}

func NewScheduleHandler(schedules *service.ScheduleService) *ScheduleHandler {
	return &ScheduleHandler{schedules: schedules}
}

func (h *ScheduleHandler) List(c *gin.Context) {
	rows, err := h.schedules.List()
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, rows)
}

func (h *ScheduleHandler) Create(c *gin.Context) {
	var input service.ScheduleInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid body")
		return
	}
	row, err := h.schedules.Create(input)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, row)
}

func (h *ScheduleHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, http.StatusBadRequest, 400, "invalid id")
		return
	}
	var input service.ScheduleInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid body")
		return
	}
	row, err := h.schedules.Update(id, input)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, row)
}

func (h *ScheduleHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, http.StatusBadRequest, 400, "invalid id")
		return
	}
	if err := h.schedules.Delete(id); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, true)
}

func (h *ScheduleHandler) RunNow(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, http.StatusBadRequest, 400, "invalid id")
		return
	}
	row, err := h.schedules.RunNow(id)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, row)
}

func (h *ScheduleHandler) Result(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Fail(c, http.StatusBadRequest, 400, "invalid id")
		return
	}
	completedOnly := false
	if value := c.Query("completed"); value != "" {
		completedOnly, err = strconv.ParseBool(value)
		if err != nil {
			response.Fail(c, http.StatusBadRequest, 400, "invalid completed")
			return
		}
	}
	var result *service.ScheduleExecutionResult
	if completedOnly {
		result, err = h.schedules.CompletedResult(id)
	} else {
		result, err = h.schedules.Result(id)
	}
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, result)
}
