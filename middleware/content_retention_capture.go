package middleware

import (
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/content_retention"
	"github.com/gin-gonic/gin"
)

// retentionCaptureBuffer reserves capacity before allocating so active streams
// and completed records draw from the same memory budget.
type retentionCaptureBuffer struct {
	data     []byte
	reserved int64
	failed   bool
}

func (b *retentionCaptureBuffer) extend(n, limit int) []byte {
	if n <= 0 || b.failed {
		return nil
	}
	start := len(b.data)
	size := start + n
	if size > cap(b.data) {
		next := min(limit, max(4096, 2*cap(b.data), size))
		// Prefer reserving space for subsequent writes but still accept this
		// chunk if only its exact size fits the remaining shared budget.
		if !reserveContentRetentionBytes(int64(next)) {
			next = size
			if !reserveContentRetentionBytes(int64(next)) {
				b.failed = true
				b.release()
				return nil
			}
		}
		data := make([]byte, start, next)
		copy(data, b.data)
		b.release()
		b.data, b.reserved = data, int64(next)
	}
	b.data = b.data[:size]
	return b.data[start:]
}

func (b *retentionCaptureBuffer) release() {
	if b.reserved > 0 {
		retentionQueueBytes.Add(-b.reserved)
	}
	b.data = nil
	b.reserved = 0
}

type contentRetentionWriter struct {
	gin.ResponseWriter
	response  retentionCaptureBuffer
	maxBytes  int
	truncated bool
}

func (w *contentRetentionWriter) captureWrite(n int) []byte {
	kept := min(n, w.maxBytes-len(w.response.data))
	w.truncated = w.truncated || kept < n
	return w.response.extend(kept, w.maxBytes)
}

func (w *contentRetentionWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	copy(w.captureWrite(n), data)
	return n, err
}

func (w *contentRetentionWriter) WriteString(value string) (int, error) {
	n, err := w.ResponseWriter.WriteString(value)
	copy(w.captureWrite(n), value)
	return n, err
}

func (w *contentRetentionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// contentRetentionRequestReader observes the body only if the downstream
// handler reads it, leaving the timing and errors of that read unchanged.
type contentRetentionRequestReader struct {
	io.ReadCloser
	mu       sync.Mutex
	buffer   retentionCaptureBuffer
	complete bool
	failed   bool
	stopped  bool
}

func (r *contentRetentionRequestReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.stopped {
		if n > 0 {
			if n > int(maxContentRetentionQueueBytes)-len(r.buffer.data) {
				r.buffer.failed = true
				r.buffer.release()
			} else {
				copy(r.buffer.extend(n, int(maxContentRetentionQueueBytes)), p)
			}
		}
		r.complete = r.complete || err == io.EOF
		r.failed = r.failed || err != nil && err != io.EOF
	}
	return n, err
}

func (r *contentRetentionRequestReader) finish(expectedSize int64) (retentionCaptureBuffer, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	buffer := r.buffer
	r.buffer = retentionCaptureBuffer{}
	// A decompressed body can have a different size from Content-Length.
	// A successful EOF is authoritative even when that header differs.
	complete := !r.failed && (r.complete || expectedSize > 0 && int64(len(buffer.data)) == expectedSize)
	return buffer, complete
}

func (r *contentRetentionRequestReader) release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	r.buffer.release()
}

func ContentRetention() gin.HandlerFunc {
	return contentRetentionHandler(enqueueContentRetentionRecord)
}

func contentRetentionHandler(enqueue func(contentRetentionRecord) bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		userID := c.GetInt("id")
		policy := content_retention.PolicyForUser(userID)
		if userID <= 0 || !policy.HasRules() {
			c.Next()
			return
		}
		if group := retentionTokenGroup(c); group != "auto" && !policy.Allows(group) {
			c.Next()
			return
		}

		var request retentionCaptureBuffer
		defer request.release()
		var reader *contentRetentionRequestReader
		contentLength := c.Request.ContentLength
		original, _ := c.Get(common.KeyBodyStorage)
		if storage, ok := original.(common.BodyStorage); ok {
			size := storage.Size()
			if reserveContentRetentionBytes(size) {
				request.reserved = size
				var err error
				request.data, err = storage.Bytes()
				request.failed = err != nil
			} else {
				request.failed = true
			}
		} else if c.Request.Body != nil && c.Request.Body != http.NoBody {
			reader = &contentRetentionRequestReader{ReadCloser: c.Request.Body}
			c.Request.Body = reader
			defer reader.release()
		}
		if request.failed {
			c.Next()
			group := retainedGroup(c)
			if policy.Allows(group) && content_retention.Matches(userID, group) {
				noteContentRetentionDrop(c, "request snapshot is unavailable or exceeds the shared memory budget")
			}
			return
		}

		start := time.Now()
		originalWriter := c.Writer
		writer := &contentRetentionWriter{
			ResponseWriter: originalWriter,
			maxBytes:       policy.MaxResponseBytes,
		}
		defer writer.response.release()
		defer func() { c.Writer = originalWriter }()
		c.Writer = writer
		c.Next()

		group := retainedGroup(c)
		// An auto-group retry can leave or enter the configured group. Check
		// the result against both the starting and current rules before saving.
		if !policy.Allows(group) || !content_retention.Matches(userID, group) {
			return
		}
		if reader != nil {
			var complete bool
			request, complete = reader.finish(contentLength)
			if !complete || request.failed {
				noteContentRetentionDrop(c, "request snapshot is incomplete or exceeds the shared memory budget")
				return
			}
		}
		if writer.response.failed {
			noteContentRetentionDrop(c, "response snapshot exceeds the shared memory budget")
			return
		}

		finished := time.Now()
		record := contentRetentionRecord{
			Time:         finished.UTC(),
			RequestID:    c.GetString(common.RequestIdKey),
			UserID:       userID,
			Username:     c.GetString("username"),
			TokenID:      c.GetInt("token_id"),
			TokenName:    c.GetString("token_name"),
			Group:        group,
			Method:       c.Request.Method,
			Path:         c.Request.URL.Path,
			Status:       writer.Status(),
			DurationMS:   finished.Sub(start).Milliseconds(),
			ClientIP:     c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			RequestBody:  request.data,
			ResponseBody: writer.response.data,
			ContentType:  writer.Header().Get("Content-Type"),
			Truncated:    writer.truncated,
			queueBytes:   request.reserved + writer.response.reserved,
		}
		metadataBytes := int64(len(record.RequestID) + len(record.Username) + len(record.TokenName) +
			len(record.Group) + len(record.Method) + len(record.Path) + len(record.ClientIP) +
			len(record.UserAgent) + len(record.ContentType))
		if !reserveContentRetentionBytes(metadataBytes) {
			noteContentRetentionDrop(c, "record metadata exceeds the shared memory budget")
			return
		}
		record.queueBytes += metadataBytes
		if !enqueue(record) {
			retentionQueueBytes.Add(-metadataBytes)
			noteContentRetentionDrop(c, "write queue is full")
			return
		}
		// The worker will release the reservation once the record is written.
		request.reserved, writer.response.reserved = 0, 0
	}
}

func retentionTokenGroup(c *gin.Context) string {
	if group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup); group != "" {
		return group
	}
	return common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
}

func retainedGroup(c *gin.Context) string {
	if group := retentionTokenGroup(c); group != "auto" {
		return group
	}
	return common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
}

func noteContentRetentionDrop(c *gin.Context, reason string) {
	count := retentionDropped.Add(1)
	if count == 1 || count%256 == 0 {
		logger.LogError(c, common.LogText("content retention record dropped: %s (%d total)", reason, count))
	}
}
