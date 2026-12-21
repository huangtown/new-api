package model

import (
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The text paths compute a cache-aware total and pass it through; every other
// caller predates the field. The fallback is what keeps their rows identical
// to what they wrote before TokenUsed existed.
func TestTokenUsedForQuotaData(t *testing.T) {
	cases := []struct {
		name   string
		params RecordConsumeLogParams
		want   int
	}{
		{
			name:   "cache-aware total wins",
			params: RecordConsumeLogParams{PromptTokens: 2, CompletionTokens: 1182, TokenUsed: 72705},
			want:   72705,
		},
		{
			name:   "task and midjourney callers fall back",
			params: RecordConsumeLogParams{PromptTokens: 0, CompletionTokens: 0},
			want:   0,
		},
		{
			name:   "audio caller falls back",
			params: RecordConsumeLogParams{PromptTokens: 320, CompletionTokens: 128},
			want:   448,
		},
		{
			name:   "a cache-only Claude request is not mistaken for unset",
			params: RecordConsumeLogParams{PromptTokens: 0, CompletionTokens: 0, TokenUsed: 61080},
			want:   61080,
		},
		{
			// OpenRouter pricing can push PromptTokens below zero; the old
			// formula wrote that negative straight into the aggregation.
			name:   "a negative fallback is floored at zero",
			params: RecordConsumeLogParams{PromptTokens: -10, CompletionTokens: 0},
			want:   0,
		},
		{
			name:   "an overflowing fallback saturates",
			params: RecordConsumeLogParams{PromptTokens: math.MaxInt, CompletionTokens: 1},
			want:   math.MaxInt32,
		},
		{
			name:   "a total beyond the per-request bound is capped",
			params: RecordConsumeLogParams{TokenUsed: math.MaxInt},
			want:   math.MaxInt32,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tokenUsedForQuotaData(tc.params))
		})
	}
}

func TestSumReportedTokens(t *testing.T) {
	cases := []struct {
		name        string
		counts      []int
		want        int
		wantClamped bool
	}{
		{name: "plain sum", counts: []int{2, 61080, 10441, 1182}, want: 72705},
		{name: "no counts", counts: nil, want: 0},
		{name: "a negative count is read as zero", counts: []int{1000, -500, 10}, want: 1010, wantClamped: true},
		{name: "one count beyond the bound", counts: []int{math.MaxInt32 + 1}, want: math.MaxInt32, wantClamped: true},
		{name: "a sum that would wrap around", counts: []int{math.MaxInt/2 + 1, math.MaxInt/2 + 1}, want: math.MaxInt32, wantClamped: true},
		{name: "exactly the bound is not clamped", counts: []int{math.MaxInt32 - 1, 1}, want: math.MaxInt32},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, clamped := SumReportedTokens(tc.counts...)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantClamped, clamped)
		})
	}
}

// Storage only: TokenUsed arrives precomputed here, so this proves the value
// reaches the hourly aggregation row. The path from real upstream usage to
// that row is covered by TestPostTextConsumeQuotaRecordsCacheAwareTokenUsed.
func TestRecordConsumeLogWritesTokenUsedIntoQuotaData(t *testing.T) {
	truncateTables(t)

	previousDataExport := common.DataExportEnabled
	common.DataExportEnabled = true
	t.Cleanup(func() { common.DataExportEnabled = previousDataExport })

	// LogQuotaData only buffers into CacheQuotaData; SaveQuotaDataCache is what
	// writes the hourly rows. Isolate the buffer and flush it explicitly so the
	// assertion sees exactly this test's two requests.
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		CacheQuotaDataLock.Lock()
		CacheQuotaData = make(map[string]*QuotaData)
		CacheQuotaDataLock.Unlock()
	})

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.RequestIdKey, "token-used-e2e")

	const userId = 9001

	// A Claude text request: the cache-aware total the settlement path passes.
	other := NewLogOther()
	other.SetPublic("cache_tokens", 140000)
	other.SetPublic("cache_write_tokens", 1521)
	RecordConsumeLog(ctx, userId, RecordConsumeLogParams{
		ChannelId:               1,
		PromptTokens:            2,
		CompletionTokens:        1182,
		TokenUsed:               72705,
		OriginalCacheReadTokens: 70000,
		ModelName:               "claude-sonnet-4-5",
		Quota:                   100,
		Group:                   "default",
		Other:                   other,
	})
	// A task-style caller: no cache concept, TokenUsed left at zero.
	RecordConsumeLog(ctx, userId, RecordConsumeLogParams{
		ChannelId:        1,
		PromptTokens:     320,
		CompletionTokens: 128,
		ModelName:        "video-model",
		Quota:            100,
		Group:            "default",
	})

	SaveQuotaDataCache()

	var rows []QuotaData
	require.NoError(t, DB.Where("user_id = ?", userId).Order("model_name").Find(&rows).Error)
	require.Len(t, rows, 2)

	// Same hourly bucket, so the two rows must each carry their own figure.
	byModel := map[string]int{}
	cacheReadByModel := map[string]int64{}
	cacheWriteByModel := map[string]int64{}
	for _, row := range rows {
		byModel[row.ModelName] += row.TokenUsed
		cacheReadByModel[row.ModelName] += row.CacheReadTokens
		cacheWriteByModel[row.ModelName] += row.CacheCreationTokens
	}
	assert.Equal(t, 72705, byModel["claude-sonnet-4-5"], "cache read and write must be counted")
	assert.Equal(t, int64(70000), cacheReadByModel["claude-sonnet-4-5"], "usage charts use the actual reads")
	assert.Equal(t, int64(1521), cacheWriteByModel["claude-sonnet-4-5"])
	assert.Equal(t, 320+128, byModel["video-model"], "callers without cache must keep the old total")
}

// TPM reads the same cache-aware total as the hourly aggregation. A row written
// before the token_used column existed reads it as zero and falls back to the
// prompt+completion it was recorded with, so the 60-second window is right
// from the first minute after an upgrade and needs no backfill.
func TestSumUsedQuotaTpmCountsCacheAwareTotal(t *testing.T) {
	truncateTables(t)
	previousDataExport := common.DataExportEnabled
	common.DataExportEnabled = false
	t.Cleanup(func() { common.DataExportEnabled = previousDataExport })

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.RequestIdKey, "tpm-cache-aware")

	const userId, channelId = 9002, 7301
	now := time.Now().Unix()

	// What the current code writes for a Claude request with heavy cache use.
	RecordConsumeLog(ctx, userId, RecordConsumeLogParams{
		ChannelId:        channelId,
		PromptTokens:     2,
		CompletionTokens: 1182,
		TokenUsed:        72705,
		ModelName:        "claude-sonnet-4-5",
		Quota:            100,
		Group:            "default",
	})
	for _, log := range []*Log{
		// Written before token_used existed: the column reads as zero.
		{UserId: userId, CreatedAt: now, Type: LogTypeConsume, ChannelId: channelId, PromptTokens: 100, CompletionTokens: 20},
		// A legacy negative sum must not shrink the window.
		{UserId: userId, CreatedAt: now, Type: LogTypeConsume, ChannelId: channelId, PromptTokens: -50},
		// Outside the window, or not a consume log: excluded as before.
		{UserId: userId, CreatedAt: now - 120, Type: LogTypeConsume, ChannelId: channelId, TokenUsed: 5000},
		{UserId: userId, CreatedAt: now, Type: LogTypeError, ChannelId: channelId, PromptTokens: 999},
	} {
		require.NoError(t, createLog(log))
	}

	var written Log
	require.NoError(t, LOG_DB.Where("request_id = ?", "tpm-cache-aware").First(&written).Error)
	assert.Equal(t, 72705, written.TokenUsed, "the consume log stores the cache-aware total")

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "", "", channelId, "")
	require.NoError(t, err)
	assert.Equal(t, 3, stat.Rpm)
	// The old formula summed 2+1182+100+20-50 = 1,254.
	assert.Equal(t, 72705+120, stat.Tpm)
}
