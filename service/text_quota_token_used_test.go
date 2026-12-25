package service

import (
	"fmt"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// token_used is the "tokens consumed upstream" total behind the dashboard, the
// flow diagram, the model ranking and the per-key breakdown. It has to count
// cache reads and cache writes because upstream bills them, without counting
// them twice where prompt_tokens already holds the cached prefix.
//
// Each case below pins one origin of the usage: an original Claude snapshot,
// a legacy Claude gateway answering in OpenAI format, OpenAI, Gemini, and
// OpenRouter with and without a snapshot. Billing is asserted alongside where
// it matters, because the statistic must never move the charge.

func newTokenUsedContext() *gin.Context {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	return ctx
}

// newTokenUsedRelayInfo prices like the repository's legacy Claude fixture
// (TestCalculateTextQuotaSummaryHandlesLegacyClaudeDerivedOpenAIUsage), so the
// expected quotas can be checked by hand.
func newTokenUsedRelayInfo(format types.RelayFormat) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		RelayFormat:     format,
		OriginModelName: "claude-sonnet-4-5",
		PriceData: hosttypes.PriceData{
			ModelRatio:           1,
			CompletionRatio:      5,
			CacheRatio:           0.1,
			CacheCreationRatio:   1.25,
			CacheCreation5mRatio: 1.25,
			CacheCreation1hRatio: 2,
			GroupRatioInfo:       hosttypes.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}
}

// claudeUpstreamUsage mirrors what the Claude adaptor hands to settlement
// (relay/channel/claude/relay-claude.go): the wire fields plus the original
// Claude usage snapshot that settlement canonicalizes.
func claudeUpstreamUsage(claude *dto.ClaudeUsage) *dto.Usage {
	return &dto.Usage{
		PromptTokens:     claude.InputTokens,
		CompletionTokens: claude.OutputTokens,
		TotalTokens:      claude.InputTokens + claude.OutputTokens,
		UsageSemantic:    dto.BillingUsageSemanticAnthropic,
		BillingUsage:     dto.NewClaudeMessagesBillingUsage(claude),
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         claude.CacheReadInputTokens,
			CachedCreationTokens: claude.CacheCreationInputTokens,
		},
		ClaudeCacheCreation5mTokens: claude.GetCacheCreation5mTokens(),
		ClaudeCacheCreation1hTokens: claude.GetCacheCreation1hTokens(),
	}
}

// legacyClaudeDerivedUsage is the repository's fixture for an older Claude
// gateway answering in OpenAI format: no usage semantic, Claude cache fields,
// and a prompt that EXCLUDES cache, which is why pricing never subtracts it.
func legacyClaudeDerivedUsage(cachedTokens int) *dto.Usage {
	return &dto.Usage{
		PromptTokens:                62,
		CompletionTokens:            95,
		PromptTokensDetails:         dto.InputTokenDetails{CachedTokens: cachedTokens},
		ClaudeCacheCreation5mTokens: 586,
	}
}

// reviewClaudeSnapshot is a Claude snapshot whose input 70 excludes cache read
// 30 and cache write 20, with output 7: 127 tokens the upstream processed.
func reviewClaudeSnapshot() *dto.ClaudeUsage {
	return &dto.ClaudeUsage{InputTokens: 70, OutputTokens: 7, CacheReadInputTokens: 30, CacheCreationInputTokens: 20}
}

// The production log 202611250441325726439738268d9d6erm9eOcF: input 2,
// output 1182, cache read 61080, cache write (5m) 10441.
func TestTokenUsedCountsClaudeCacheReadAndWrite(t *testing.T) {
	usage := claudeUpstreamUsage(&dto.ClaudeUsage{
		InputTokens:              2,
		OutputTokens:             1182,
		CacheReadInputTokens:     61080,
		CacheCreationInputTokens: 10441,
		CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 10441},
	})

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatClaude), effectiveBillingUsage(usage))

	require.True(t, summary.IsClaudeUsageSemantic)
	assert.Equal(t, 72705, summary.TokenUsed)
	assert.Equal(t, 1184, summary.TotalTokens, "the tiered billing input must not change")
}

// OpenAI's prompt_tokens already holds the cached prefix. Adding the cache
// again would report 132,262 instead of 71,182.
func TestTokenUsedDoesNotDoubleCountOpenAICachedPrompt(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:        70000,
		CompletionTokens:    1182,
		TotalTokens:         71182,
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 61080},
	}

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatOpenAI), usage)

	require.False(t, summary.IsClaudeUsageSemantic)
	assert.Equal(t, 71182, summary.TokenUsed)
}

// A legacy Claude gateway reports cache separately from prompt, exactly like
// Claude does; the pricing proves it by never subtracting the cache.
func TestTokenUsedCountsLegacyClaudeDerivedCache(t *testing.T) {
	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatOpenAI), legacyClaudeDerivedUsage(3544))

	assert.Equal(t, 62+3544+586+95, summary.TokenUsed)
	// 62 + 3544*0.1 + 586*1.25 + 95*5 = 1624.9 => 1624, unchanged.
	assert.Equal(t, 1624, summary.Quota)
}

// CacheReadAmplificationRatio inflates the wire cache read so the slice is
// billed at a higher rate. The multiplier is a price, so the statistic counts
// the upstream's own number while the charge keeps the multiplier.
func TestTokenUsedCountsUpstreamCacheWhenRelayAmplifies(t *testing.T) {
	relayInfo := newTokenUsedRelayInfo(types.RelayFormatOpenAI)
	relayInfo.OriginalCachedTokens = 3544

	summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, legacyClaudeDerivedUsage(3544*2))

	assert.Equal(t, 62+3544+586+95, summary.TokenUsed)
	// 62 + 7088*0.1 + 586*1.25 + 95*5 = 1978.3 => 1978: the charge is amplified.
	assert.Equal(t, 1978, summary.Quota)
}

// Gemini's promptTokenCount is the total effective prompt, cached content
// included.
func TestTokenUsedDoesNotDoubleCountGeminiCachedPrompt(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     999,
		CompletionTokens: 999,
		BillingUsage: dto.NewGeminiChatBillingUsage(&dto.GeminiUsageMetadata{
			PromptTokenCount:        100,
			ToolUsePromptTokenCount: 5,
			CandidatesTokenCount:    20,
			ThoughtsTokenCount:      3,
			TotalTokenCount:         128,
			CachedContentTokenCount: 7,
		}),
	}

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatOpenAI), effectiveBillingUsage(usage))

	require.Equal(t, dto.BillingUsageSemanticGemini, summary.UsageSemantic)
	assert.Equal(t, 105+23, summary.TokenUsed)
}

// OpenRouter answers a Claude request with an OpenAI-style prompt that holds
// the cache; pricing subtracts the cache from it. The statistic must use the
// prompt as reported, before that adjustment.
func TestTokenUsedKeepsOpenRouterReportedPrompt(t *testing.T) {
	relayInfo := &relaycommon.RelayInfo{
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "anthropic/claude-3.7-sonnet",
		ChannelMeta:             &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenRouter},
		PriceData: hosttypes.PriceData{
			ModelRatio:         1,
			CompletionRatio:    1,
			CacheRatio:         0.1,
			CacheCreationRatio: 1.25,
			GroupRatioInfo:     hosttypes.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}
	usage := &dto.Usage{
		PromptTokens:        2604,
		CompletionTokens:    383,
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 2432},
	}

	summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, usage)

	assert.Equal(t, 2604+383, summary.TokenUsed)
	// Pricing is the repository's pre-existing OpenRouter behavior, unchanged.
	assert.Equal(t, 172, summary.PromptTokens)
	assert.Equal(t, 798, summary.Quota)
}

// With an original Claude snapshot the prompt already excludes cache, so the
// OpenRouter adjustment must not leak into the statistic: the same snapshot
// reports the same total on any channel.
func TestTokenUsedCountsClaudeSnapshotOnOpenRouter(t *testing.T) {
	for name, channelMeta := range map[string]*relaycommon.ChannelMeta{
		"OpenRouter channel": {ChannelType: constant.ChannelTypeOpenRouter},
		"Claude channel":     {ChannelType: constant.ChannelTypeAnthropic},
	} {
		t.Run(name, func(t *testing.T) {
			relayInfo := newTokenUsedRelayInfo(types.RelayFormatOpenAI)
			relayInfo.ChannelMeta = channelMeta

			summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, effectiveBillingUsage(claudeUpstreamUsage(reviewClaudeSnapshot())))

			assert.Equal(t, 127, summary.TokenUsed)
		})
	}
}

// In a multi-level gateway the wire cache read can differ from the snapshot:
// the upstream already amplified 30 to 60, and this relay amplified 60 again.
// OriginalCachedTokens records the wire figure this relay received, but the
// snapshot never passed through either amplification.
func TestTokenUsedPrefersSnapshotCacheOverWireFigure(t *testing.T) {
	usage := claudeUpstreamUsage(reviewClaudeSnapshot())
	usage.PromptTokensDetails.CachedTokens = 120
	relayInfo := newTokenUsedRelayInfo(types.RelayFormatOpenAI)
	relayInfo.OriginalCachedTokens = 60

	summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, effectiveBillingUsage(usage))

	assert.Equal(t, 127, summary.TokenUsed)
}

// Split 5m/1h cache writes are counted once, not on top of their aggregate.
func TestTokenUsedCountsSplitCacheWriteOnce(t *testing.T) {
	usage := claudeUpstreamUsage(&dto.ClaudeUsage{
		InputTokens:              10,
		OutputTokens:             5,
		CacheReadInputTokens:     1000,
		CacheCreationInputTokens: 300,
		CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 100, Ephemeral1hInputTokens: 200},
	})

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatClaude), effectiveBillingUsage(usage))

	assert.Equal(t, 10+1000+300+5, summary.TokenUsed)
}

// Without upstream usage the summary falls back to the local prompt estimate.
func TestTokenUsedFallsBackToPromptEstimate(t *testing.T) {
	relayInfo := newTokenUsedRelayInfo(types.RelayFormatClaude)
	relayInfo.SetEstimatePromptTokens(321)

	summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, nil)

	assert.Equal(t, 321, summary.TokenUsed)
}

// A cache-only Claude request bills entirely through cache and must still show
// up in the statistic.
func TestTokenUsedCountsCacheOnlyRequest(t *testing.T) {
	usage := claudeUpstreamUsage(&dto.ClaudeUsage{CacheReadInputTokens: 61080})

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatClaude), effectiveBillingUsage(usage))

	assert.Equal(t, 61080, summary.TokenUsed)
	assert.Greater(t, summary.Quota, 0, "a cache-only request is still billable")
}

// Upstream counts are untrusted. A negative slice must not drag the total
// below what the other slices add up to.
func TestTokenUsedIgnoresNegativeUpstreamCounts(t *testing.T) {
	usage := claudeUpstreamUsage(&dto.ClaudeUsage{InputTokens: 1000, OutputTokens: 10, CacheReadInputTokens: -500})

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatClaude), effectiveBillingUsage(usage))

	assert.Equal(t, 1000+10, summary.TokenUsed)
}

// An absurd report must saturate instead of wrapping into a negative, which
// the aggregation would otherwise mistake for an unset total.
func TestTokenUsedSaturatesInsteadOfWrapping(t *testing.T) {
	huge := math.MaxInt/2 + 1
	usage := claudeUpstreamUsage(&dto.ClaudeUsage{InputTokens: huge, OutputTokens: 1, CacheReadInputTokens: huge})

	summary := calculateTextQuotaSummary(newTokenUsedContext(), newTokenUsedRelayInfo(types.RelayFormatClaude), effectiveBillingUsage(usage))

	assert.Equal(t, math.MaxInt32, summary.TokenUsed)
}

func TestPerformanceCacheTokenSignalsUseProtocolDenominators(t *testing.T) {
	openAI := &dto.Usage{
		PromptTokens:        899,
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 821},
	}
	input, cached := performanceCacheTokenSignals(nil, openAI, 821, 0)
	assert.Equal(t, int64(899), input)
	assert.Equal(t, int64(821), cached)

	claude := effectiveBillingUsage(claudeUpstreamUsage(&dto.ClaudeUsage{
		InputTokens:              100,
		CacheReadInputTokens:     30,
		CacheCreationInputTokens: 20,
	}))
	input, cached = performanceCacheTokenSignals(&relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude}, claude, 30, 0)
	assert.Equal(t, int64(150), input)
	assert.Equal(t, int64(30), cached)

	rawClaude := &dto.Usage{
		PromptTokens:  100,
		UsageSemantic: dto.BillingUsageSemanticAnthropic,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         30,
			CachedCreationTokens: 20,
		},
	}
	input, cached = performanceCacheTokenSignals(&relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude}, rawClaude, 30, 0)
	assert.Equal(t, int64(150), input)
	assert.Equal(t, int64(30), cached)
}

// The cases above stop at the summary. This one runs the real settlement and
// logging path down to the hourly aggregation row the dashboard reads and the
// consume log TPM reads, and checks the statistic and the charge independently:
// the cache must land in token_used while the wallet is charged exactly the
// logged quota.
func TestPostTextConsumeQuotaRecordsCacheAwareTokenUsed(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.QuotaData{}))
	previousDataExport := common.DataExportEnabled
	common.DataExportEnabled = true
	resetQuotaDataCache := func() {
		model.CacheQuotaDataLock.Lock()
		model.CacheQuotaData = make(map[string]*model.QuotaData)
		model.CacheQuotaDataLock.Unlock()
	}
	resetQuotaDataCache()
	t.Cleanup(func() {
		common.DataExportEnabled = previousDataExport
		resetQuotaDataCache()
		model.DB.Exec("DELETE FROM quota_data")
	})

	cases := []struct {
		name          string
		format        types.RelayFormat
		usage         *dto.Usage
		wantTokenUsed int
		wantQuota     int
	}{
		{
			name:          "legacy Claude-derived OpenAI usage",
			format:        types.RelayFormatOpenAI,
			usage:         legacyClaudeDerivedUsage(3544),
			wantTokenUsed: 62 + 3544 + 586 + 95,
			// 62 + 3544*0.1 + 586*1.25 + 95*5 = 1624.9
			wantQuota: 1624,
		},
		{
			name:   "Claude upstream with its usage snapshot",
			format: types.RelayFormatClaude,
			usage: claudeUpstreamUsage(&dto.ClaudeUsage{
				InputTokens:              2,
				OutputTokens:             1182,
				CacheReadInputTokens:     61080,
				CacheCreationInputTokens: 10441,
				CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 10441},
			}),
			wantTokenUsed: 72705,
			// 2 + 61080*0.1 + 10441*1.25 + 1182*5 = 25071.25
			wantQuota: 25071,
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t)
			id := 9100 + index
			const wallet = 10_000_000
			tokenKey := fmt.Sprintf("sk-token-used-%d", index)
			seedUser(t, id, wallet)
			seedToken(t, id, id, tokenKey, wallet)
			seedChannel(t, id)

			ctx := newTokenUsedContext()
			ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			info := newTokenUsedRelayInfo(tc.format)
			info.UserId = id
			info.TokenId = id
			info.TokenKey = tokenKey
			info.UsingGroup = "default"
			// Above the low-balance threshold, so the async notifier stays idle.
			info.UserQuota = wallet
			info.ChannelMeta = &relaycommon.ChannelMeta{ChannelId: id}

			PostTextConsumeQuota(ctx, info, tc.usage, nil)
			assert.True(t, info.PerformanceCacheObserved)
			assert.True(t, info.PerformanceCacheHit)
			assert.Greater(t, info.PerformanceCacheInputTokens, int64(0))
			assert.Greater(t, info.PerformanceCacheReadTokens, int64(0))
			model.SaveQuotaDataCache()

			var row model.QuotaData
			require.NoError(t, model.DB.Where("user_id = ?", id).First(&row).Error)
			assert.Equal(t, tc.wantTokenUsed, row.TokenUsed, "token_used must count cache read and cache write")
			assert.Equal(t, tc.wantQuota, row.Quota)

			log := getLastLog(t)
			require.NotNil(t, log)
			assert.Equal(t, tc.wantQuota, log.Quota)
			assert.Equal(t, tc.wantTokenUsed, log.TokenUsed, "the consume log carries the same total")

			stat, err := model.SumUsedQuota(model.LogTypeConsume, 0, 0, "", "", "", id, "")
			require.NoError(t, err)
			assert.Equal(t, 1, stat.Rpm)
			assert.Equal(t, tc.wantTokenUsed, stat.Tpm, "TPM must read the same cache-aware total")

			remaining, err := model.GetUserQuota(id, true)
			require.NoError(t, err)
			assert.Equal(t, wallet-tc.wantQuota, remaining, "the wallet must be charged exactly the logged quota")
		})
	}
}
