package controller

import (
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/content_retention"
	"github.com/gin-gonic/gin"
)

func GetContentRetentionStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	common.ApiSuccess(c, middleware.RetentionStatus())
}

func UpdateContentRetention(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	// This endpoint only accepts configuration, never archive content.
	var request struct {
		Enabled       *bool                    `json:"enabled"`
		Rules         []content_retention.Rule `json:"rules"`
		MaxResponseMB int                      `json:"max_response_mb"`
		RetentionDays int                      `json:"retention_days"`
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil || common.Unmarshal(data, &request) != nil || request.Enabled == nil || request.Rules == nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	config := content_retention.Config{
		Enabled: *request.Enabled, Rules: request.Rules,
		MaxResponseMB: request.MaxResponseMB, RetentionDays: request.RetentionDays,
	}
	if _, err := content_retention.ValidateConfig(config); err != nil {
		common.ApiErrorT(c, "Enter valid retention rules JSON")
		return
	}
	if err := model.StoreContentRetentionConfig(config); err != nil {
		common.SysError(common.LogText("content retention settings could not be saved"))
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Failed to save content retention settings"))
		return
	}
	GetContentRetentionStatus(c)
}
