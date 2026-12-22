package content_retention

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateRulesJSON(t *testing.T) {
	rules, err := ValidateRulesJSON(`[{"user_id":12,"groups":["default","*"]}]`)
	require.NoError(t, err)
	require.Equal(t, []Rule{{UserID: 12, Groups: []string{"default", "*"}}}, rules)
	_, err = ValidateRulesJSON(`[{"user_id":0,"groups":["default"]}]`)
	require.Error(t, err)
	_, err = ValidateRulesJSON(`[{"user_id":12,"groups":[]}]`)
	require.Error(t, err)
}

func TestLegacyRulesFromEnvironment(t *testing.T) {
	rules, err := parseLegacyRules("12:default,12:vip,20:*")
	require.NoError(t, err)
	require.Len(t, rules, 2)
}

func TestPublishedPolicyKeepsUserAndGroupRulesIndependent(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Publish(previous) })
	config := Config{Enabled: true, Rules: []Rule{
		{UserID: 12, Groups: []string{"default"}},
		{UserID: 12, Groups: []string{"vip"}},
		{UserID: 20, Groups: []string{"*"}},
	}, MaxResponseMB: 16, RetentionDays: 30}
	Publish(config)
	starting := PolicyForUser(12)
	config.Rules[0].Groups[0] = "changed"
	configCopy := Current()
	configCopy.Rules[1].Groups[0] = "changed"
	assert.True(t, starting.Allows("default"))
	assert.True(t, starting.Allows("vip"))
	assert.False(t, starting.Allows("changed"))
	assert.Equal(t, 16<<20, starting.MaxResponseBytes)
	assert.True(t, Matches(20, "another-group"))
	assert.False(t, Matches(20, ""))
	assert.False(t, Matches(99, "default"))
	assert.True(t, Matches(12, "default"))
	assert.True(t, Matches(12, "vip"))

	config.Enabled = false
	Publish(config)
	assert.True(t, starting.Allows("vip"))
	assert.False(t, Matches(12, "vip"))
}
