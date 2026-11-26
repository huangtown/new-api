package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// OpenRouter's billing branch converts OpenRouter's OpenAI-style totals, whose
// prompt already holds the cached prefix, into Claude semantics by subtracting
// the cache slices. An original Claude usage snapshot is already in Claude
// semantics, so converting it again priced the uncached input as
// max(input - cache_read - cache_write, 0): the same request billed less on an
// OpenRouter-type channel than on any other, and its log recorded a negative
// prompt. A snapshot reaches an OpenRouter-type channel when the upstream is
// another new-api, which serializes its billing_usage sidecar into
// OpenAI-format responses.
func TestOpenRouterBillsClaudeSnapshotLikeAnyChannel(t *testing.T) {
	cases := []struct {
		name       string
		claude     *dto.ClaudeUsage
		wantPrompt int
		wantQuota  int
	}{
		{
			name:       "cache smaller than input",
			claude:     &dto.ClaudeUsage{InputTokens: 70, OutputTokens: 7, CacheReadInputTokens: 30, CacheCreationInputTokens: 20},
			wantPrompt: 70,
			// 70 + 30*0.1 + 20*1.25 + 7*5
			wantQuota: 133,
		},
		{
			name: "Claude Code shaped",
			claude: &dto.ClaudeUsage{
				InputTokens:              2,
				OutputTokens:             1182,
				CacheReadInputTokens:     61080,
				CacheCreationInputTokens: 10441,
				CacheCreation:            &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 10441},
			},
			wantPrompt: 2,
			// 2 + 61080*0.1 + 10441*1.25 + 1182*5 = 25071.25
			wantQuota: 25071,
		},
		{
			name:       "large uncached input",
			claude:     &dto.ClaudeUsage{InputTokens: 20000, OutputTokens: 500, CacheReadInputTokens: 50000},
			wantPrompt: 20000,
			// 20000 + 50000*0.1 + 500*5
			wantQuota: 27500,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// What an upstream new-api sends for a Claude channel serving an
			// OpenAI-format client (relay/channel/claude/relay-claude.go).
			wire, err := common.Marshal(dto.OpenAITextResponse{Usage: *relayconvert.UsageFromClaudeUsage(claudeUpstreamUsage(tc.claude))})
			require.NoError(t, err)

			for name, channelType := range map[string]int{
				"OpenRouter channel": constant.ChannelTypeOpenRouter,
				"OpenAI channel":     constant.ChannelTypeOpenAI,
			} {
				// OpenaiHandler unmarshals the upstream body straight into
				// dto.Usage, sidecar included.
				var parsed dto.OpenAITextResponse
				require.NoError(t, common.Unmarshal(wire, &parsed))
				relayInfo := newTokenUsedRelayInfo(types.RelayFormatClaude)
				relayInfo.ChannelMeta = &relaycommon.ChannelMeta{ChannelType: channelType}

				summary := calculateTextQuotaSummary(newTokenUsedContext(), relayInfo, effectiveBillingUsage(&parsed.Usage))

				require.True(t, summary.IsClaudeUsageSemantic, name)
				assert.Equal(t, tc.wantPrompt, summary.PromptTokens, "%s: the snapshot's uncached input is priced as reported", name)
				assert.Equal(t, tc.wantQuota, summary.Quota, name)
			}
		})
	}
}
