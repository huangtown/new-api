/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

const (
	statusMirrorUpstream       = "https://claude.syixn.com"
	statusMirrorMaxBytes       = 1 << 20
	statusMirrorAccessCookie   = "new_api_status_access"
	statusMirrorAccessTTL      = 12 * time.Hour
	statusMirrorManagementEnv  = "STATUS_MIRROR_MANAGEMENT_KEY"
	statusMirrorClaudeShareKey = "fczpHqlowW1JA7HiSJBSMlVrlwPTJR1Z1NYMzvqHJAU"
)

var statusMirrorHTTPClient = &http.Client{Timeout: 10 * time.Second}

func GetStatusMirror(c *gin.Context) {
	identifier := c.Param("token")
	token, ok := resolveStatusMirrorToken(identifier)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status share token"})
		return
	}
	if !statusMirrorAccessGranted(c, identifier) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    "STATUS_MIRROR_AUTH_REQUIRED",
			"message": "management key required",
		})
		return
	}

	request, err := http.NewRequestWithContext(
		c.Request.Context(),
		http.MethodGet,
		statusMirrorUpstream+"/api/public/status/"+token,
		nil,
	)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "unable to create upstream request"})
		return
	}
	request.Header.Set("Accept", "application/json")

	response, err := statusMirrorHTTPClient.Do(request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "status source is unavailable"})
		return
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, statusMirrorMaxBytes+1))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "unable to read status source"})
		return
	}
	if len(body) > statusMirrorMaxBytes {
		c.JSON(http.StatusBadGateway, gin.H{"error": "status source response is too large"})
		return
	}

	contentType := response.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Header("Cache-Control", "no-store")
	c.Data(response.StatusCode, contentType, body)
}

type statusMirrorAccessRequest struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
}

func AuthorizeStatusMirror(c *gin.Context) {
	var request statusMirrorAccessRequest
	if err := common.DecodeJsonBody(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	_, ok := resolveStatusMirrorToken(request.Scope)
	if !ok || strings.TrimSpace(request.Key) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid management key"})
		return
	}

	configuredKey := strings.TrimSpace(os.Getenv(statusMirrorManagementEnv))
	if configuredKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "status management key is not configured"})
		return
	}

	providedDigest := sha256.Sum256([]byte(request.Key))
	configuredDigest := sha256.Sum256([]byte(configuredKey))
	if subtle.ConstantTimeCompare(providedDigest[:], configuredDigest[:]) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid management key"})
		return
	}

	writeStatusMirrorAccessCookie(c, request.Scope, configuredKey)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func resolveStatusMirrorToken(identifier string) (string, bool) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "claude" {
		return statusMirrorClaudeShareKey, true
	}
	if !isStatusMirrorToken(identifier) {
		return "", false
	}
	return identifier, true
}

func statusMirrorAccessGranted(c *gin.Context, identifier string) bool {
	configuredKey := strings.TrimSpace(os.Getenv(statusMirrorManagementEnv))
	if configuredKey == "" {
		return false
	}

	rawCookie, err := c.Cookie(statusMirrorAccessCookie)
	if err != nil {
		return false
	}
	expiresAtRaw, signature, ok := strings.Cut(rawCookie, ".")
	if !ok {
		return false
	}
	expiresAt, err := strconv.ParseInt(expiresAtRaw, 10, 64)
	if err != nil || expiresAt <= time.Now().Unix() {
		return false
	}
	expectedSignature := statusMirrorAccessSignature(identifier, expiresAt, configuredKey)
	return subtle.ConstantTimeCompare([]byte(signature), []byte(expectedSignature)) == 1
}

func writeStatusMirrorAccessCookie(c *gin.Context, identifier, managementKey string) {
	expiresAt := time.Now().Add(statusMirrorAccessTTL)
	expiresAtUnix := expiresAt.Unix()
	cookieValue := strconv.FormatInt(expiresAtUnix, 10) + "." + statusMirrorAccessSignature(identifier, expiresAtUnix, managementKey)
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     statusMirrorAccessCookie,
		Value:    cookieValue,
		Path:     "/",
		MaxAge:   int(statusMirrorAccessTTL / time.Second),
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   common.SessionCookieSecure || c.Request.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

func statusMirrorAccessSignature(identifier string, expiresAt int64, managementKey string) string {
	return common.GenerateHMACWithKey(
		[]byte(common.SessionSecret+"\x00"+managementKey),
		"new-api/status-mirror/v1/"+identifier+"/"+strconv.FormatInt(expiresAt, 10),
	)
}

func isStatusMirrorToken(token string) bool {
	if len(token) < 16 || len(token) > 128 {
		return false
	}
	for _, character := range token {
		if !((character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			strings.ContainsRune("-_", character)) {
			return false
		}
	}
	return true
}
