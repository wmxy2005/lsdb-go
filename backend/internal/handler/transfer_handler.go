package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"lsdb-go/backend/internal/middleware"
	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type TransferHandler struct{ transfer *service.TransferService }

func NewTransferHandler(transfer *service.TransferService) *TransferHandler {
	return &TransferHandler{transfer: transfer}
}

// Stream is the SSE receive channel: it registers the device and streams
// welcome / peers / text / file-offer / ping events until the client leaves.
func (h *TransferHandler) Stream(c *gin.Context) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		response.Fail(c, http.StatusInternalServerError, 500, "streaming unsupported")
		return
	}

	username := ""
	if claims := middleware.CurrentClaims(c); claims != nil {
		username = claims.Name
	}
	_, replay, ch, cancel := h.transfer.Connect(
		c.Query("deviceId"),
		c.Query("name"),
		c.Query("kind"),
		middleware.CurrentUserID(c),
		username,
	)
	defer cancel()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.WriteHeaderNow()
	flusher.Flush()

	for _, event := range replay {
		if !writeTransferEvent(c, flusher, event) {
			return
		}
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			if !writeTransferEvent(c, flusher, event) {
				return
			}
		case <-ticker.C:
			if !writeTransferEvent(c, flusher, service.TransferEvent{Type: "ping"}) {
				return
			}
		}
	}
}

type transferTextRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
	Text string `json:"text"`
}

func (h *TransferHandler) SendText(c *gin.Context) {
	var req transferTextRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid request")
		return
	}
	if err := h.transfer.SendText(req.From, req.To, req.Text, middleware.CurrentUserID(c)); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, nil)
}

func (h *TransferHandler) Upload(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "missing file")
		return
	}
	src, err := fileHeader.Open()
	if err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid file")
		return
	}
	defer src.Close()

	rec, err := h.transfer.SaveUpload(
		c.Query("from"),
		c.Query("to"),
		fileHeader.Filename,
		fileHeader.Header.Get("Content-Type"),
		middleware.CurrentUserID(c),
		src,
		service.TransferUploadMeta{
			Batch: service.TransferBatchMeta{
				ID:    c.Query("batchId"),
				Total: parsePositiveInt(c.Query("batchTotal")),
				Index: parsePositiveInt(c.Query("batchIndex")),
			},
			ClipboardKind: c.Query("clipboardKind"),
		},
	)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"transferId": rec.ID})
}

func parsePositiveInt(value string) int {
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func (h *TransferHandler) Download(c *gin.Context) {
	rec, err := h.transfer.OpenDownload(c.Param("id"))
	if err != nil {
		response.FailErr(c, err)
		return
	}
	if rec.Mime != "" {
		c.Header("Content-Type", rec.Mime)
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(rec.Name)))
	http.ServeFile(c.Writer, c.Request, rec.Path)
}

type transferRenameRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *TransferHandler) Rename(c *gin.Context) {
	var req transferRenameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid request")
		return
	}
	if err := h.transfer.Rename(req.ID, req.Name, middleware.CurrentUserID(c)); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, nil)
}

func (h *TransferHandler) Delete(c *gin.Context) {
	if err := h.transfer.DeleteFile(c.Param("id"), middleware.CurrentUserID(c)); err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, nil)
}

func writeTransferEvent(c *gin.Context, flusher http.Flusher, event service.TransferEvent) bool {
	payload, err := json.Marshal(event)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(c.Writer, "id: %s\r\nevent: %s\r\ndata: %s\r\n\r\n", event.ID, event.Type, payload); err != nil {
		return false
	}
	flusher.Flush()
	return true
}
