package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

const panicResponseMessage = "Internal server error. Please submit an issue here: https://github.com/Calcium-Ion/new-api"

func RelayPanicRecover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				stackTrace := string(debug.Stack())
				common.SysLog(common.LogText("panic detected: %v", err))
				common.SysLog(common.LogText("stacktrace from panic: %s", stackTrace))
				method, path := "", ""
				if c.Request != nil && c.Request.URL != nil {
					method, path = c.Request.Method, c.Request.URL.Path
				}
				detail := fmt.Sprintf("Panic: %s\n\nStack:\n%s\n\nRequest: %s %s",
					common.PublicErrorText(fmt.Sprint(err)), stackTrace, method, path)
				gopool.Go(func() {
					service.NotifyError("Relay Panic", detail)
				})
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"message": panicResponseMessage,
						"type":    "new_api_panic",
					},
				})
				c.Abort()
			}
		}()
		c.Next()
	}
}

// PanicRecover is the server-wide panic recovery. Gin logs the panic stack
// through common.ErrorLogWriter so it reaches the current log file.
func PanicRecover() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(common.ErrorLogWriter, func(c *gin.Context, err any) {
		common.SysLog(common.LogText("panic detected: %v", err))
		method, path := "", ""
		if c.Request != nil && c.Request.URL != nil {
			method, path = c.Request.Method, c.Request.URL.Path
		}
		detail := fmt.Sprintf("Panic: %s\n\nRequest: %s %s", common.PublicErrorText(fmt.Sprint(err)), method, path)
		gopool.Go(func() { service.NotifyError("HTTP Server Panic", detail) })
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": panicResponseMessage,
				"type":    "new_api_panic",
			},
		})
	})
}
