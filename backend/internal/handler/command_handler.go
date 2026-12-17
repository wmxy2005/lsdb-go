package handler

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type CommandHandler struct{ commands *service.CommandService }

func NewCommandHandler(commands *service.CommandService) *CommandHandler {
	return &CommandHandler{commands: commands}
}

func (h *CommandHandler) commandName(c *gin.Context) string {
	if name := c.Param("name"); name != "" {
		return name
	}
	return c.Param("type")
}

func (h *CommandHandler) syncArgs(c *gin.Context) service.SyncArgs {
	return service.SyncArgs{
		Base:     c.Query("base"),
		Category: c.Query("category"),
		Item:     c.Query("item"),
	}
}

func (h *CommandHandler) Run(c *gin.Context) {
	output, err := h.commands.RunWithArgs(h.commandName(c), c.Query("path"), h.syncArgs(c))
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, output)
}

func (h *CommandHandler) Start(c *gin.Context) {
	result, err := h.commands.StartCommandTask(h.commandName(c), c.Query("path"), h.syncArgs(c))
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, result)
}

func (h *CommandHandler) Cancel(c *gin.Context) {
	if err := h.commands.CancelCommandTask(c.Query("processId")); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, true)
}

func (h *CommandHandler) Stream(c *gin.Context) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		response.Fail(c, http.StatusInternalServerError, 500, "streaming unsupported")
		return
	}

	read, ch, cancel, err := h.commands.SubscribeCommandTaskStream(c.Query("processId"))
	if err != nil {
		response.FailErr(c, err)
		return
	}
	defer cancel()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.WriteHeaderNow()
	flusher.Flush()

	cursor := c.GetHeader("Last-Event-ID")
	writePending := func() bool {
		for _, event := range read(cursor) {
			if !writeCommandTaskEvent(c, flusher, event) {
				return false
			}
			cursor = event.ID()
			if event.Event == "done" || event.Event == "error" {
				return false
			}
		}
		return true
	}
	if !writePending() || ch == nil {
		return
	}

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case _, ok := <-ch:
			if !writePending() || !ok {
				return
			}
		}
	}
}

func writeCommandTaskEvent(c *gin.Context, flusher http.Flusher, event service.CommandTaskEvent) bool {
	payload, err := json.Marshal(event.Data)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(c.Writer, "id: %s\r\nevent: %s\r\ndata: %s\r\n\r\n", event.ID(), event.Event, payload); err != nil {
		return false
	}
	flusher.Flush()
	return true
}
