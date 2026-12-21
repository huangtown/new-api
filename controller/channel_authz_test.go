package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelHasSensitiveChanges(t *testing.T) {
	baseURL := "https://api.example.com"
	headerOverride := `{"Authorization":"Bearer {api_key}"}`
	origin := &model.Channel{
		Type:           1,
		Key:            "old-key",
		BaseURL:        &baseURL,
		HeaderOverride: &headerOverride,
		Models:         "gpt-4o",
		Group:          "default",
	}

	t.Run("non-sensitive routing fields", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Models = "gpt-4o,gpt-4o-mini"
		updated.Group = "vip"

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"models": updated.Models,
			"group":  updated.Group,
		}))
	})

	t.Run("key change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Key = "new-key"

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"key": updated.Key}))
	})

	t.Run("base url change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		newBaseURL := "https://leak.example.com"
		updated.BaseURL = &newBaseURL

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"base_url": newBaseURL}))
	})

	t.Run("header override change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		newHeaderOverride := `{"X-Key":"{api_key}"}`
		updated.HeaderOverride = &newHeaderOverride

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"header_override": newHeaderOverride}))
	})

	t.Run("omitted sensitive fields do not use zero values", func(t *testing.T) {
		updated := PatchChannel{}
		updated.Id = origin.Id
		updated.Priority = origin.Priority

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"priority": 10}))
	})

	t.Run("unknown field fails closed", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"future_secret_field": "x"}))
	})

	t.Run("status is operational", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Status = common.ChannelStatusManuallyDisabled

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"status": updated.Status}))
	})

	t.Run("read-only fields are ignored by sensitivity check", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Balance = 99
		updated.UsedQuota = 100
		updated.ResponseTime = 200

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"balance":       updated.Balance,
			"used_quota":    updated.UsedQuota,
			"response_time": updated.ResponseTime,
		}))
	})
}

func TestClearChannelReadOnlyFields(t *testing.T) {
	channel := PatchChannel{Channel: model.Channel{
		CreatedTime:        11,
		TestTime:           22,
		ResponseTime:       33,
		Balance:            44.5,
		BalanceUpdatedTime: 55,
		UsedQuota:          66,
		Models:             "gpt-4o",
		Group:              "default",
	}}

	clearChannelReadOnlyFields(&channel, map[string]any{
		"created_time":         channel.CreatedTime,
		"test_time":            channel.TestTime,
		"response_time":        channel.ResponseTime,
		"balance":              channel.Balance,
		"balance_updated_time": channel.BalanceUpdatedTime,
		"used_quota":           channel.UsedQuota,
		"models":               channel.Models,
		"group":                channel.Group,
	})

	assert.Zero(t, channel.CreatedTime)
	assert.Zero(t, channel.TestTime)
	assert.Zero(t, channel.ResponseTime)
	assert.Zero(t, channel.Balance)
	assert.Zero(t, channel.BalanceUpdatedTime)
	assert.Zero(t, channel.UsedQuota)
	assert.Equal(t, "gpt-4o", channel.Models)
	assert.Equal(t, "default", channel.Group)
}

func TestUpdateChannelRejectsStatusField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/channel/",
		bytes.NewBufferString(`{"id":1,"status":2}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")

	UpdateChannel(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.False(t, response.Success)
}

func TestChannelStatusValidation(t *testing.T) {
	assert.True(t, isManageableChannelStatus(common.ChannelStatusEnabled))
	assert.True(t, isManageableChannelStatus(common.ChannelStatusManuallyDisabled))
	assert.False(t, isManageableChannelStatus(common.ChannelStatusAutoDisabled))
	assert.False(t, isManageableChannelStatus(0))
}

func TestGlobalChannelPriorityRespectsVisibleGroups(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	gin.SetMode(gin.TestMode)

	channels := []model.Channel{
		{Name: "visible A", Group: "default", Priority: common.GetPointer(int64(3))},
		{Name: "visible B", Group: "default", Priority: common.GetPointer(int64(2))},
		{Name: "hidden C", Group: "other", Priority: common.GetPointer(int64(2))},
	}
	require.NoError(t, model.DB.Create(&channels).Error)
	before, err := model.GetChannelPriorityOrder()
	require.NoError(t, err)
	move, err := common.Marshal(model.ChannelPriorityMove{
		Revision: before.Revision,
		ID:       channels[0].Id,
		TargetID: channels[1].Id,
		Position: "after",
	})
	require.NoError(t, err)

	for _, tc := range []struct {
		name          string
		visibleGroups *string
		wantStatus    int
	}{
		{name: "restricted", visibleGroups: common.GetPointer(`["default"]`), wantStatus: http.StatusForbidden},
		{name: "malformed restriction", visibleGroups: common.GetPointer(`invalid`), wantStatus: http.StatusForbidden},
		{name: "unrestricted", wantStatus: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := model.User{
				Username:      "priority-" + tc.name,
				AffCode:       "priority-" + tc.name,
				Role:          common.RoleAdminUser,
				Status:        common.UserStatusEnabled,
				VisibleGroups: tc.visibleGroups,
			}
			require.NoError(t, model.DB.Create(&user).Error)

			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", user.Id)
			c.Set("role", user.Role)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/channel/priority/order", nil)
			GetChannelPriorityOrder(c)
			assert.Equal(t, tc.wantStatus, recorder.Code)
			if tc.wantStatus == http.StatusOK {
				var response struct {
					Success bool                       `json:"success"`
					Data    model.ChannelPriorityOrder `json:"data"`
				}
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				assert.True(t, response.Success)
				assert.Equal(t, before.Items, response.Data.Items)
				return
			}

			recorder = httptest.NewRecorder()
			c, _ = gin.CreateTestContext(recorder)
			c.Set("id", user.Id)
			c.Set("role", user.Role)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/priority/reorder", bytes.NewReader(move))
			ReorderChannelPriority(c)
			assert.Equal(t, http.StatusForbidden, recorder.Code)
		})
	}
	after, err := model.GetChannelPriorityOrder()
	require.NoError(t, err)
	assert.Equal(t, before.Items, after.Items)
}

func TestChannelOperationsRespectVisibleGroups(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	gin.SetMode(gin.TestMode)
	require.NoError(t, model.DB.AutoMigrate(&model.AuthFlow{}))
	viewer := model.User{
		Username:      "scoped-channel-admin",
		Role:          common.RoleAdminUser,
		Status:        common.UserStatusEnabled,
		VisibleGroups: common.GetPointer(`["default"]`),
	}
	require.NoError(t, model.DB.Create(&viewer).Error)
	channels := []model.Channel{
		{Name: "visible", Group: "default", Key: "visible-fixture-key"},
		{Name: "hidden", Group: "other", Key: "hidden-fixture-key", ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 1}},
	}
	require.NoError(t, model.DB.Create(&channels).Error)
	const sessionID = "channel-group-fixture-session"
	const plugin = "channel-group-fixture-plugin"
	flow, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose:   model.AuthFlowPurposePluginLogin,
		Provider:  plugin,
		UserId:    viewer.Id,
		SessionId: sessionID,
		Payload:   fmt.Sprintf(`{"channel_id":%d}`, channels[1].Id),
		ExpiresAt: time.Now().Add(time.Minute),
	})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, method, body string
		handler            gin.HandlerFunc
		channelID          int
		wantStatus         int
	}{
		{name: "read visible credential summary", method: http.MethodGet, handler: GetPluginCredentials, channelID: channels[0].Id, wantStatus: http.StatusOK},
		{name: "read hidden credential summary", method: http.MethodGet, handler: GetPluginCredentials, channelID: channels[1].Id, wantStatus: http.StatusForbidden},
		{name: "hidden key status", method: http.MethodPost, handler: ManageMultiKeys, body: fmt.Sprintf(`{"channel_id":%d,"action":"get_key_status"}`, channels[1].Id), wantStatus: http.StatusForbidden},
		{name: "start hidden credential login", method: http.MethodPost, handler: StartPluginLogin, channelID: channels[1].Id, body: `{}`, wantStatus: http.StatusForbidden},
		{name: "continue hidden credential login", method: http.MethodPost, handler: ContinuePluginLogin, channelID: channels[1].Id, body: fmt.Sprintf(`{"flow":%q,"input":{"poll":true}}`, flow), wantStatus: http.StatusForbidden},
		{name: "callback for hidden credential", method: http.MethodPost, handler: CompletePluginLoginCallback, body: fmt.Sprintf(`{"plugin":%q,"params":{"state":%q}}`, plugin, flow), wantStatus: http.StatusForbidden},
		{name: "hidden balance", method: http.MethodGet, handler: UpdateChannelBalance, channelID: channels[1].Id, wantStatus: http.StatusForbidden},
		{name: "global balance update", method: http.MethodGet, handler: UpdateAllChannelsBalance, wantStatus: http.StatusForbidden},
		{name: "global balance progress", method: http.MethodGet, handler: GetChannelBalanceTask, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", viewer.Id)
			c.Set("role", viewer.Role)
			c.Set("session_id", sessionID)
			c.Set("auth_version", int64(1))
			c.Set("session_version", int64(1))
			c.Request = httptest.NewRequest(tc.method, "/api/channel", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(tc.channelID)}}
			tc.handler(c)

			assert.Equal(t, tc.wantStatus, recorder.Code, recorder.Body.String())
			var response struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, tc.wantStatus == http.StatusOK, response.Success)
		})
	}
}

// TestChannelFieldsAreClassified guards the fail-closed sensitivity check: every
// JSON field of PatchChannel (including the embedded model.Channel) must be listed
// in channelSensitiveFields, channelNonSensitiveFields, or
// channelOperationalFields. A newly added field that is left unclassified will
// fail this test, forcing a conscious permission decision instead of silently
// defaulting either way.
func TestChannelFieldsAreClassified(t *testing.T) {
	classified := func(name string) bool {
		if _, ok := channelSensitiveFields[name]; ok {
			return true
		}
		if _, ok := channelNonSensitiveFields[name]; ok {
			return true
		}
		if _, ok := channelOperationalFields[name]; ok {
			return true
		}
		_, ok := channelReadOnlyFields[name]
		return ok
	}

	var collect func(rt reflect.Type) []string
	collect = func(rt reflect.Type) []string {
		var names []string
		for i := 0; i < rt.NumField(); i++ {
			field := rt.Field(i)
			if field.Anonymous && field.Type.Kind() == reflect.Struct {
				names = append(names, collect(field.Type)...)
				continue
			}
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" || name == "-" {
				continue
			}
			names = append(names, name)
		}
		return names
	}

	for _, name := range collect(reflect.TypeFor[PatchChannel]()) {
		assert.Truef(t, classified(name),
			"channel field %q is not classified; add it to channelSensitiveFields, channelNonSensitiveFields, channelOperationalFields, or channelReadOnlyFields in channel_authz.go", name)
	}
}
