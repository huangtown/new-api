package model

import (
	"math"
	"net/http/httptest"
	"testing"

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
	RecordConsumeLog(ctx, userId, RecordConsumeLogParams{
		ChannelId:        1,
		PromptTokens:     2,
		CompletionTokens: 1182,
		TokenUsed:        72705,
		ModelName:        "claude-sonnet-4-5",
		Quota:            100,
		Group:            "default",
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
	for _, row := range rows {
		byModel[row.ModelName] += row.TokenUsed
	}
	assert.Equal(t, 72705, byModel["claude-sonnet-4-5"], "cache read and write must be counted")
	assert.Equal(t, 320+128, byModel["video-model"], "callers without cache must keep the old total")
}
