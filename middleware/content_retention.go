package middleware

import (
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/content_retention"
	"github.com/gin-gonic/gin"
)

type contentRetentionRecord struct {
	Time         time.Time `json:"time"`
	RequestID    string    `json:"request_id"`
	UserID       int       `json:"user_id"`
	Username     string    `json:"username,omitempty"`
	TokenID      int       `json:"token_id"`
	TokenName    string    `json:"token_name,omitempty"`
	Group        string    `json:"group"`
	Method       string    `json:"method"`
	Path         string    `json:"path"`
	Status       int       `json:"status"`
	DurationMS   int64     `json:"duration_ms"`
	ClientIP     string    `json:"client_ip,omitempty"`
	UserAgent    string    `json:"user_agent,omitempty"`
	ContentType  string    `json:"content_type,omitempty"`
	Truncated    bool      `json:"response_truncated,omitempty"`
	RequestBody  []byte    `json:"-"`
	ResponseBody []byte    `json:"-"`
	queueBytes   int64
}

var (
	retentionQueue       = make(chan contentRetentionRecord, 128)
	retentionWorkerOnce  sync.Once
	retentionDropped     atomic.Uint64
	retentionWriteErrors atomic.Uint64
	retentionQueueBytes  atomic.Int64
	retentionTimeZone    = time.FixedZone("Asia/Shanghai", 8*60*60)
)

const maxContentRetentionQueueBytes int64 = 256 << 20
const retentionArchiveSuffix = ".jsonl.gz"

func reserveContentRetentionBytes(size int64) bool {
	for {
		current := retentionQueueBytes.Load()
		if size < 0 || current > maxContentRetentionQueueBytes-size {
			return false
		}
		if retentionQueueBytes.CompareAndSwap(current, current+size) {
			return true
		}
	}
}

func enqueueContentRetentionRecord(record contentRetentionRecord) bool {
	StartContentRetentionWorker()
	select {
	case retentionQueue <- record:
		return true
	default:
		return false
	}
}

// StartContentRetentionWorker also runs the expiry schedule on idle nodes.
func StartContentRetentionWorker() {
	retentionWorkerOnce.Do(func() {
		go func() {
			if err := cleanupContentRetentionFiles(time.Now()); err != nil {
				common.SysError(common.LogText("content retention cleanup failed: %v", err))
			}
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case record := <-retentionQueue:
					if !content_retention.Matches(record.UserID, record.Group) {
						retentionQueueBytes.Add(-record.queueBytes)
						continue
					}
					err := writeContentRetentionRecord(record)
					retentionQueueBytes.Add(-record.queueBytes)
					if err != nil {
						retentionDropped.Add(1)
						count := retentionWriteErrors.Add(1)
						if count == 1 || count%256 == 0 {
							common.SysError(common.LogText("content retention write failed: %v", err))
						}
					}
				case now := <-ticker.C:
					if err := cleanupContentRetentionFiles(now); err != nil {
						common.SysError(common.LogText("content retention cleanup failed: %v", err))
					}
				}
			}
		}()
	})
}

func openContentRetentionDirectory(create bool) (*os.Root, error) {
	directory := content_retention.Directory()
	if create {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return nil, errors.New("content retention requires a private archive directory")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = root.Close()
		return nil, errors.New("content retention directory changed during open")
	}
	return root, nil
}

func writeContentRetentionRecord(record contentRetentionRecord) (err error) {
	root, err := openContentRetentionDirectory(true)
	if err != nil {
		return err
	}
	defer root.Close()

	name := record.Time.In(retentionTimeZone).Format(time.DateOnly) + retentionArchiveSuffix
	var file *os.File
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		file, err = root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			info, err = root.Lstat(name)
		}
	}
	if err != nil {
		return err
	}
	if file == nil {
		if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
			return errors.New("content retention archive is not a private regular file")
		}
		file, err = root.OpenFile(name, os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if info != nil && !os.SameFile(info, opened) {
		return errors.New("content retention archive changed during open")
	}
	// The file descriptor holds the lock until Close. Take the size after
	// acquiring the lock because another process might have just appended.
	if err := lockContentRetentionArchive(file); err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	compressor := gzip.NewWriter(file)
	err = errors.Join(writeContentRetentionJSON(compressor, record), compressor.Close())
	if err != nil {
		return errors.Join(err, file.Truncate(size))
	}
	return nil
}

// Encode payloads in bounded chunks so JSON escaping cannot allocate another
// full copy of an in-flight archive record. Invalid UTF-8 is losslessly base64.
func writeContentRetentionJSON(w io.Writer, record contentRetentionRecord) error {
	metadata, err := common.Marshal(record)
	if err != nil {
		return err
	}
	if _, err := w.Write(metadata[:len(metadata)-1]); err != nil {
		return err
	}
	for _, body := range []struct {
		key  string
		data []byte
	}{
		{key: "request_body", data: record.RequestBody},
		{key: "response_body", data: record.ResponseBody},
	} {
		isText := utf8.Valid(body.data)
		if !isText {
			if _, err := fmt.Fprintf(w, ",%q:\"base64\"", body.key+"_encoding"); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, ",%q:\"", body.key); err != nil {
			return err
		}
		if isText {
			for len(body.data) > 0 {
				n := min(len(body.data), 32<<10)
				for n < len(body.data) && !utf8.RuneStart(body.data[n]) {
					n--
				}
				escaped, err := common.Marshal(string(body.data[:n]))
				if err != nil {
					return err
				}
				if _, err = w.Write(escaped[1 : len(escaped)-1]); err != nil {
					return err
				}
				body.data = body.data[n:]
			}
		} else {
			encoder := base64.NewEncoder(base64.StdEncoding, w)
			if _, err := encoder.Write(body.data); err != nil {
				return err
			}
			if err := encoder.Close(); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "\""); err != nil {
			return err
		}
	}
	_, err = io.WriteString(w, "}\n")
	return err
}

func cleanupContentRetentionFiles(now time.Time) error {
	days, ready := content_retention.ExpiryDays()
	if !ready {
		return nil
	}
	root, err := openContentRetentionDirectory(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	local := now.In(retentionTimeZone)
	cutoff := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, retentionTimeZone)
	cutoff = cutoff.AddDate(0, 0, -days)
	var firstErr error
	for _, entry := range entries {
		if retentionArchiveExpired(entry.Name(), entry.Type(), cutoff) {
			if err := root.Remove(entry.Name()); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func retentionArchiveExpired(name string, mode os.FileMode, cutoff time.Time) bool {
	date, matched := strings.CutSuffix(name, retentionArchiveSuffix)
	if !matched || !mode.IsRegular() || len(date) != len(time.DateOnly) {
		return false
	}
	day, err := time.ParseInLocation(time.DateOnly, date, retentionTimeZone)
	return err == nil && day.Before(cutoff)
}

func RetentionStatus() gin.H {
	config := content_retention.Current()
	return gin.H{
		"enabled":         config.Enabled && len(config.Rules) > 0,
		"rules":           config.Rules,
		"max_response_mb": config.MaxResponseMB,
		"retention_days":  config.RetentionDays,
		"directory":       content_retention.Directory(),
		"dropped_records": retentionDropped.Load(),
		"write_errors":    retentionWriteErrors.Load(),
	}
}
