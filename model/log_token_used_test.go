package model

import (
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
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tokenUsedForQuotaData(tc.params))
		})
	}
}

// The unit tests above prove the arithmetic; this one proves the value actually
// reaches the hourly aggregation row the dashboard, the flow diagram and the
// model ranking all read.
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
