package middleware

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/content_retention"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContentRetentionJSONPreservesTextAndBinary(t *testing.T) {
	// This places a multi-byte rune across the writer's chunk boundary.
	text := strings.Repeat("a", (32<<10)-1) + "中\r\n\"\\\x00"
	binary := []byte{0xff, 0x00, 0xc3}
	var output bytes.Buffer
	require.NoError(t, writeContentRetentionJSON(&output, contentRetentionRecord{
		RequestBody: []byte(text), ResponseBody: binary, Truncated: true,
	}))
	var got struct {
		RequestBody  string `json:"request_body"`
		ResponseBody string `json:"response_body"`
		Encoding     string `json:"response_body_encoding"`
		Truncated    bool   `json:"response_truncated"`
	}
	require.NoError(t, common.Unmarshal(output.Bytes(), &got))
	assert.Equal(t, text, got.RequestBody)
	assert.Equal(t, "base64", got.Encoding)
	assert.True(t, got.Truncated)
	decoded, err := base64.StdEncoding.DecodeString(got.ResponseBody)
	require.NoError(t, err)
	assert.Equal(t, binary, decoded)
}

func TestContentRetentionExpiryOnlySelectsDatedRegularArchives(t *testing.T) {
	cutoff := time.Date(2026, 12, 21, 0, 0, 0, 0, retentionTimeZone)
	assert.True(t, retentionArchiveExpired("2026-12-20.jsonl.gz", 0, cutoff))
	assert.False(t, retentionArchiveExpired("2026-12-21.jsonl.gz", 0, cutoff))
	assert.False(t, retentionArchiveExpired("2026-02-31.jsonl.gz", 0, cutoff))
	assert.False(t, retentionArchiveExpired("backup.jsonl.gz", 0, cutoff))
	assert.False(t, retentionArchiveExpired("2026-12-20.jsonl.gz", os.ModeSymlink, cutoff))
}

func TestContentRetentionWriterPreservesClientResponseAndBoundsCopy(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &contentRetentionWriter{ResponseWriter: c.Writer, maxBytes: 3}
	t.Cleanup(writer.response.release)

	c.Writer = writer
	_, err := c.Writer.Write([]byte("abcdef"))
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "abcdef", recorder.Body.String())
	require.Equal(t, "abc", string(writer.response.data))
	require.True(t, writer.truncated)
}

func TestContentRetentionWriterPreservesGinHeaderCommitAndSSEFlush(t *testing.T) {
	tests := []struct {
		name   string
		commit func(*contentRetentionWriter)
		status int
	}{
		{"tentative status can still change", nil, http.StatusBadRequest},
		{"explicit commit", func(w *contentRetentionWriter) { w.WriteHeaderNow() }, http.StatusAccepted},
		{"SSE flush commits", func(w *contentRetentionWriter) { w.Flush() }, http.StatusAccepted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			writer := &contentRetentionWriter{ResponseWriter: c.Writer, maxBytes: 64}
			t.Cleanup(writer.response.release)
			writer.Header().Set("Content-Type", "text/event-stream")
			writer.WriteHeader(http.StatusAccepted)
			require.False(t, writer.Written())
			if tt.commit != nil {
				tt.commit(writer)
				require.Equal(t, http.StatusAccepted, recorder.Code)
			}
			writer.WriteHeader(http.StatusBadRequest)
			_, err := writer.WriteString("data: reply\n\n")
			require.NoError(t, err)
			assert.Equal(t, tt.status, recorder.Code)
			assert.Equal(t, "data: reply\n\n", recorder.Body.String())
			assert.Equal(t, recorder.Body.Bytes(), writer.response.data)
			assert.Equal(t, "text/event-stream", recorder.Result().Header.Get("Content-Type"))
		})
	}
}

func TestContentRetentionAuthorizesFinalAutoGroupAndKeepsOriginalRequest(t *testing.T) {
	previous := content_retention.Current()
	t.Cleanup(func() { content_retention.Publish(previous) })
	matching := content_retention.Config{
		Enabled:       true,
		Rules:         []content_retention.Rule{{UserID: 42, Groups: []string{"vip"}}},
		MaxResponseMB: content_retention.DefaultMaxResponseMB,
		RetentionDays: content_retention.DefaultRetentionDays,
	}

	const original = `{"model":"alias","prompt":"original content"}`
	for _, tt := range []struct {
		name, initial, final string
		userID               int
		retained             bool
		cached               bool
		budgetFull           bool
		disableDuring        bool
		decompressed         bool
	}{
		{name: "retry into target", initial: "default", final: "vip", userID: 42, retained: true},
		{name: "retry away from target", initial: "vip", final: "default", userID: 42},
		{name: "retry into target with cached body", initial: "default", final: "vip", userID: 42, retained: true, cached: true},
		{name: "wrong user", initial: "vip", final: "vip", userID: 99},
		{name: "no actual group", initial: "vip", userID: 42},
		{name: "budget is full", initial: "vip", final: "vip", userID: 42, budgetFull: true},
		{name: "disabled while responding", initial: "vip", final: "vip", userID: 42, disableDuring: true},
		{name: "decompressed request body", initial: "vip", final: "vip", userID: 42, retained: true, decompressed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			content_retention.Publish(matching)
			if tt.budgetFull {
				require.True(t, reserveContentRetentionBytes(maxContentRetentionQueueBytes))
				t.Cleanup(func() { retentionQueueBytes.Add(-maxContentRetentionQueueBytes) })
			}
			var records []contentRetentionRecord
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("id", tt.userID)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "auto")
				common.SetContextKey(c, constant.ContextKeyAutoGroup, tt.initial)
				if tt.cached {
					storage, err := common.CreateBodyStorage([]byte(original))
					require.NoError(t, err)
					defer storage.Close()
					c.Set(common.KeyBodyStorage, storage)
					c.Request.Body = io.NopCloser(storage)
				}
				c.Next()
			})
			router.POST("/v1/messages", contentRetentionHandler(func(record contentRetentionRecord) bool {
				records = append(records, record)
				retentionQueueBytes.Add(-record.queueBytes)
				return true
			}), func(c *gin.Context) {
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				assert.Equal(t, original, string(body))
				c.Request.Body = io.NopCloser(strings.NewReader(`{"model":"canonical"}`))
				common.SetContextKey(c, constant.ContextKeyAutoGroup, tt.final)
				if tt.disableDuring {
					disabled := matching
					disabled.Enabled = false
					content_retention.Publish(disabled)
				}
				c.String(http.StatusOK, "%s", "reply")
			})
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(original))
			if tt.decompressed {
				req.ContentLength = int64(len(original) + 32)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			assert.Equal(t, http.StatusOK, recorder.Code)
			assert.Equal(t, "reply", recorder.Body.String())
			if !tt.retained {
				assert.Empty(t, records)
				return
			}
			require.Len(t, records, 1)
			assert.Equal(t, tt.final, records[0].Group)
			assert.Equal(t, original, string(records[0].RequestBody))
			assert.Equal(t, "reply", string(records[0].ResponseBody))
		})
	}
}
