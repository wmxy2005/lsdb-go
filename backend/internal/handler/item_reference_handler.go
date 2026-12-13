package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"lsdb-go/backend/internal/repository"
	"lsdb-go/backend/internal/response"
	"lsdb-go/backend/internal/service"
)

type ItemReferenceHandler struct{ references *service.ItemReferenceService }

func NewItemReferenceHandler(references *service.ItemReferenceService) *ItemReferenceHandler {
	return &ItemReferenceHandler{references: references}
}

func (h *ItemReferenceHandler) List(c *gin.Context) {
	page, err1 := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, err2 := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if err1 != nil || err2 != nil {
		response.FailErr(c, service.ErrInvalidReferenceRequest)
		return
	}
	data, err := h.references.List(c.Query("keyword"), page, size)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *ItemReferenceHandler) Create(c *gin.Context) {
	var input struct {
		ItemID      int64 `json:"item_id"`
		ReferenceID int64 `json:"reference_id"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.FailErr(c, service.ErrInvalidReferenceRequest)
		return
	}
	data, err := h.references.Create(input.ItemID, input.ReferenceID)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, data)
}

func (h *ItemReferenceHandler) Update(c *gin.Context) {
	itemID, err := strconv.ParseInt(c.Param("itemId"), 10, 64)
	var input struct {
		ReferenceID         int64 `json:"reference_id"`
		OriginalReferenceID int64 `json:"original_reference_id"`
	}
	if err != nil || c.ShouldBindJSON(&input) != nil {
		response.FailErr(c, service.ErrInvalidReferenceRequest)
		return
	}
	data, err := h.references.Update(itemID, input.ReferenceID, input.OriginalReferenceID)
	if err != nil {
		response.FailErrNotFound(c, err, "reference record not found")
		return
	}
	response.OK(c, data)
}

func (h *ItemReferenceHandler) Delete(c *gin.Context) {
	itemID, err := strconv.ParseInt(c.Param("itemId"), 10, 64)
	var input struct {
		OriginalReferenceID int64 `json:"original_reference_id"`
	}
	if err != nil || c.ShouldBindJSON(&input) != nil {
		response.FailErr(c, service.ErrInvalidReferenceRequest)
		return
	}
	if err := h.references.Delete(itemID, input.OriginalReferenceID); err != nil {
		response.FailErrNotFound(c, err, "reference record not found")
		return
	}
	response.OK(c, gin.H{"deleted": 1})
}

func (h *ItemReferenceHandler) DeleteBatch(c *gin.Context) {
	var input struct {
		Records []repository.ReferenceDeleteRecord `json:"records"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.FailErr(c, service.ErrInvalidReferenceRequest)
		return
	}
	deleted, err := h.references.DeleteBatch(input.Records)
	if err != nil {
		response.FailErr(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": deleted})
}
