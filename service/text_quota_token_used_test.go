package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// token_used is the reportable "tokens consumed upstream" total behind the
// dashboard, the flow diagram, the model ranking and the per-key breakdown.
// It has to count cache reads and cache writes because upstream bills them.
//
// The hard part is that the two dialects disagree about what prompt_tokens
// means: Anthropic's input_tokens EXCLUDES cache, while OpenAI's and Gemini's
// prompt_tokens INCLUDES it. Adding cache unconditionally would double-count
// every OpenAI-semantic request. The predicate below mirrors the one the
// pricing block already uses (text_quota.go, "baseTokens.Sub(...)" is reached
// only for non-Anthropic semantics), so the reported total can never disagree
// with what was actually charged.

func newTokenUsedRelayInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatClaude,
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

// The production log 202611250441325726439738268d9d6erm9eOcF: input 2,
// output 1182, cache read 61080, cache write (5m) 10441. Upstream billed all
// four slices; the old prompt+completion formula reported 1,184.
func TestTokenUsedCountsClaudeCacheReadAndWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:                2,
		CompletionTokens:            1182,
		TotalTokens:                 1184,
		InputTokens:                 2 + 61080 + 10441,
		OutputTokens:                1182,
		UsageSemantic:               dto.BillingUsageSemanticAnthropic,
		UsageSource:                 dto.BillingUsageSourceClaudeMessages,
		ClaudeCacheCreation5mTokens: 10441,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         61080,
			CachedCreationTokens: 10441,
		},
	}

	summary := calculateTextQuotaSummary(ctx, newTokenUsedRelayInfo(), usage)

	require.True(t, summary.IsClaudeUsageSemantic)
	assert.Equal(t, 72705, summary.TokenUsed)
	// The display-only total must not leak into the billing token count that
	// tiered pricing consumes.
	assert.Equal(t, 1184, summary.TotalTokens)
}

// OpenAI reports prompt_tokens already containing the cached prefix, so the
// cache slice is part of PromptTokens. Adding it again would inflate the row
// to 132,262 instead of the true 71,182.
func TestTokenUsedDoesNotDoubleCountOpenAICachedPrompt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:     70000,
		CompletionTokens: 1182,
		TotalTokens:      71182,
		UsageSemantic:    dto.BillingUsageSemanticOpenAI,
		UsageSource:      dto.BillingUsageSourceOAIChat,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 61080,
		},
	}

	summary := calculateTextQuotaSummary(ctx, newTokenUsedRelayInfo(), usage)

	require.False(t, summary.IsClaudeUsageSemantic)
	assert.Equal(t, 71182, summary.TokenUsed)
	assert.Equal(t, 61080, summary.CacheTokens, "cache is still reported separately")
}

// A legacy payload without a UsageSemantic but with Claude cache fields is
// priced as if prompt already includes cache; the reported total must agree.
func TestTokenUsedDoesNotDoubleCountLegacyClaudeDerivedUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:                70000,
		CompletionTokens:            1182,
		ClaudeCacheCreation5mTokens: 10441,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 61080,
		},
	}

	relayInfo := newTokenUsedRelayInfo()
	relayInfo.RelayFormat = types.RelayFormatOpenAI // not a Claude client request

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	require.False(t, summary.IsClaudeUsageSemantic)
	assert.Equal(t, 71182, summary.TokenUsed)
}

// CacheReadAmplificationRatio multiplies CachedTokens so the cache slice is
// billed at a higher rate. That multiplier is a price, not a physical token
// count, so the reported total must use the upstream's original number.
func TestTokenUsedUsesOriginalCachedTokensWhenAmplified(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:     2,
		CompletionTokens: 1182,
		UsageSemantic:    dto.BillingUsageSemanticAnthropic,
		UsageSource:      dto.BillingUsageSourceClaudeMessages,
		PromptTokensDetails: dto.InputTokenDetails{
			// amplified 2x from the real 30,540
			CachedTokens: 61080,
		},
	}

	relayInfo := newTokenUsedRelayInfo()
	relayInfo.OriginalCachedTokens = 30540

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	assert.Equal(t, 2+1182+30540, summary.TokenUsed)
}

// Gemini's promptTokenCount is the total effective prompt size, cached content
// included, so the cached slice is already inside PromptTokens.
func TestTokenUsedDoesNotDoubleCountGeminiCachedPrompt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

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

	relayInfo := newTokenUsedRelayInfo()
	relayInfo.RelayFormat = types.RelayFormatOpenAI

	summary := calculateTextQuotaSummary(ctx, relayInfo, effectiveBillingUsage(usage))

	require.Equal(t, dto.BillingUsageSemanticGemini, summary.UsageSemantic)
	assert.Equal(t, 105+23, summary.TokenUsed)
}

// OpenRouter's Claude billing subtracts both cache slices from PromptTokens
// before pricing. The reported total has to add them back to describe what the
// upstream really consumed.
func TestTokenUsedRestoresOpenRouterClaudeCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	relayInfo := newTokenUsedRelayInfo()
	relayInfo.OriginModelName = "anthropic/claude-sonnet-4.5"
	relayInfo.ChannelMeta = &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenRouter}

	usage := &dto.Usage{
		// 61,080 cache-read + 10,441 cache-write + 8,481 uncached input.
		PromptTokens:                80002,
		CompletionTokens:            1182,
		UsageSemantic:               dto.BillingUsageSemanticAnthropic,
		UsageSource:                 dto.BillingUsageSourceClaudeMessages,
		ClaudeCacheCreation5mTokens: 10441,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         61080,
			CachedCreationTokens: 10441,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// The pricing path shrank PromptTokens by both cache slices...
	require.Equal(t, 80002-61080-10441, summary.PromptTokens)
	// ...and the reported total adds them back to the upstream figure.
	assert.Equal(t, 80002+1182, summary.TokenUsed)
}

// Split 5m/1h cache writes must both be counted once, without double counting
// the unsplit total that usually equals their sum.
func TestTokenUsedCountsSplitCacheWriteOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:                10,
		CompletionTokens:            5,
		UsageSemantic:               dto.BillingUsageSemanticAnthropic,
		UsageSource:                 dto.BillingUsageSourceClaudeMessages,
		ClaudeCacheCreation5mTokens: 100,
		ClaudeCacheCreation1hTokens: 200,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         1000,
			CachedCreationTokens: 300,
		},
	}

	summary := calculateTextQuotaSummary(ctx, newTokenUsedRelayInfo(), usage)

	assert.Equal(t, 10+5+1000+300, summary.TokenUsed)
}

// Without upstream usage the summary falls back to a local prompt estimate and
// no cache figures; the reported total must stay finite and equal to it.
func TestTokenUsedFallsBackToPromptEstimate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	relayInfo := newTokenUsedRelayInfo()
	relayInfo.SetEstimatePromptTokens(321)

	summary := calculateTextQuotaSummary(ctx, relayInfo, nil)

	assert.Equal(t, 321, summary.TokenUsed)
	assert.Equal(t, 321, summary.PromptTokens)
	assert.Equal(t, 0, summary.CompletionTokens)
}

// A cache-only Claude request bills entirely through cache. The reported total
// must not collapse to zero, otherwise hasBillableUsage-style checks and the
// dashboard would both under-report a real charge.
func TestTokenUsedCountsCacheOnlyRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	usage := &dto.Usage{
		PromptTokens:     0,
		CompletionTokens: 0,
		UsageSemantic:    dto.BillingUsageSemanticAnthropic,
		UsageSource:      dto.BillingUsageSourceClaudeMessages,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 61080,
		},
	}

	summary := calculateTextQuotaSummary(ctx, newTokenUsedRelayInfo(), usage)

	assert.Equal(t, 61080, summary.TokenUsed)
	assert.Greater(t, summary.Quota, 0, "a cache-only request is still billable")
}
