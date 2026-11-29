package plugins_test

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJimengResponsesProtocol(t *testing.T) {
	testVideoResponsesProtocol(t, videoResponsesTestCase{
		pluginKey: "jimeng",
		model:     "jimeng_vgfm_t2v_l20",
		requestBody: map[string]any{
			"model":   "jimeng_vgfm_t2v_l20",
			"input":   "a paper boat on a river",
			"seconds": 10,
			"metadata": map[string]any{
				"aspect_ratio": "16:9",
			},
		},
		wantAction: "text_to_video",
		wantRequest: map[string]any{
			"model":    "jimeng_vgfm_t2v_l20",
			"prompt":   "a paper boat on a river",
			"duration": float64(10),
			"metadata": map[string]any{"aspect_ratio": "16:9"},
		},
		wantUsageKeys:  []string{"product", "seconds"},
		wantVendorName: "jimeng",
	})
}

func loadJimengPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := builtinplugins.Source("jimeng")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "jimeng"})
	require.NoError(t, err)
	return plugin
}

func TestJimengSubmitStateDrivesQueryReqKey(t *testing.T) {
	plugin := loadJimengPlugin(t)
	submitValue, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{
		"upstreamModel": "jimeng_vgfm_i2v_l20",
		"requestBody":   map[string]any{"images": []any{"https://cdn.example/frame.png"}},
	}, map[string]any{"body": map[string]any{"code": 10000, "data": map[string]any{"task_id": "t1"}}})
	require.NoError(t, err)
	encoded, err := common.Marshal(submitValue)
	require.NoError(t, err)
	var submit map[string]any
	require.NoError(t, common.Unmarshal(encoded, &submit))
	state, ok := submit["state"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "jimeng_vgfm_i2v_l20", state["req_key"])

	queryValue, err := plugin.Engine.Call(t.Context(), "buildQueryRequest", map[string]any{
		"taskId":  "t1",
		"action":  "text_to_video",
		"baseUrl": "https://jimeng.example",
		"apiKey":  "sk-test",
		"state":   map[string]any{"req_key": "custom_req_key"},
	})
	require.NoError(t, err)
	queryEncoded, err := common.Marshal(queryValue)
	require.NoError(t, err)
	var query map[string]any
	require.NoError(t, common.Unmarshal(queryEncoded, &query))
	var body map[string]any
	require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(query["body"]), &body))
	assert.Equal(t, "custom_req_key", body["req_key"])
	assert.Equal(t, "t1", body["task_id"])
}

func TestJimengSeedanceModelExposesSecondsUsage(t *testing.T) {
	plugin := loadJimengPlugin(t)
	schema, examples := plugin.Meta.UsageForModel("seedance-2.5-m1")
	require.NotNil(t, schema)
	assert.Equal(t, "second", schema["seconds"].Unit)
	assert.Equal(t, "second", schema["input_video_seconds"].Unit)
	assert.Equal(t, []string{"480p", "720p", "1080p"}, schema["resolution"].Enum)
	assert.Equal(t, []string{"none", "video"}, schema["video_input"].Enum)
	assert.NotEmpty(t, examples)

	value, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"duration":   10,
			"resolution": "1080p",
			"metadata": map[string]any{
				"content": []any{map[string]any{"type": "video_url"}},
			},
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var facts map[string]any
	require.NoError(t, common.Unmarshal(encoded, &facts))
	assert.Equal(t, float64(10), facts["seconds"])
	assert.Equal(t, float64(30), facts["input_video_seconds"])
	assert.Equal(t, "1080p", facts["resolution"])
	assert.Equal(t, "video", facts["video_input"])
}

func TestJimengSeedanceCompletionReplacesReferenceDuration(t *testing.T) {
	plugin := loadJimengPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
	}, map[string]any{"status": "SUCCESS"}, map[string]any{
		"data": map[string]any{
			"usage": map[string]any{
				"output_video_duration": 12,
				"input_video_duration":  8,
			},
			"resolution": "1080p",
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var facts map[string]any
	require.NoError(t, common.Unmarshal(encoded, &facts))
	assert.Equal(t, float64(12), facts["seconds"])
	assert.Equal(t, float64(8), facts["input_video_seconds"])
	assert.Equal(t, "1080p", facts["resolution"])
}

func TestJimengSeedanceReferenceDurationBoundsAndNoReferenceUsage(t *testing.T) {
	plugin := loadJimengPlugin(t)
	noReference, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
		"requestBody":   map[string]any{"duration": 5},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(noReference)
	require.NoError(t, err)
	var noReferenceFacts map[string]any
	require.NoError(t, common.Unmarshal(encoded, &noReferenceFacts))
	assert.Equal(t, float64(0), noReferenceFacts["input_video_seconds"])

	_, err = plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"duration":           5,
			"video_urls":         []any{"https://cdn.example/reference.mp4"},
			"reference_duration": 31,
		},
	})
	require.ErrorContains(t, err, "reference video duration must be between 0 and 30 seconds")
}

func TestJimengSeedanceBuildRequestKeepsDurationAndResolution(t *testing.T) {
	plugin := loadJimengPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://jimeng.example",
		"apiKey":        "sk-test",
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"prompt":     "a paper boat on a river",
			"duration":   10,
			"resolution": "720p",
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var request map[string]any
	require.NoError(t, common.Unmarshal(encoded, &request))
	var body map[string]any
	require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(request["body"]), &body))
	assert.Equal(t, "seedance-2.5-m1", body["req_key"])
	assert.Equal(t, "seedance-2.5-m1", body["model"])
	assert.Equal(t, float64(10), body["duration"])
	assert.Equal(t, "720p", body["resolution"])
}

func TestJimengSeedanceReferenceVideoUsesVideoURLsAndDuration(t *testing.T) {
	plugin := loadJimengPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://jimeng.example",
		"apiKey":        "sk-test",
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"prompt":                           "a paper boat on a river",
			"duration":                         10,
			"resolution":                       "720p",
			"input_reference":                  "https://cdn.example/reference.mp4",
			"reference_video_duration_seconds": 12,
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var request map[string]any
	require.NoError(t, common.Unmarshal(encoded, &request))
	var body map[string]any
	require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(request["body"]), &body))
	assert.Equal(t, []any{"https://cdn.example/reference.mp4"}, body["video_urls"])
	assert.Nil(t, body["image_urls"])

	usage, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"duration":                         10,
			"input_reference":                  "https://cdn.example/reference.mp4",
			"reference_video_duration_seconds": 12,
		},
	})
	require.NoError(t, err)
	usageEncoded, err := common.Marshal(usage)
	require.NoError(t, err)
	var facts map[string]any
	require.NoError(t, common.Unmarshal(usageEncoded, &facts))
	assert.Equal(t, float64(10), facts["seconds"])
	assert.Equal(t, float64(12), facts["input_video_seconds"])

	contentValue, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://jimeng.example",
		"apiKey":        "sk-test",
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"prompt":   "a paper boat on a river",
			"duration": 10,
			"metadata": map[string]any{
				"content": []any{map[string]any{
					"type":      "video_url",
					"video_url": map[string]any{"url": "https://cdn.example/content-reference.mp4"},
				}},
			},
		},
	})
	require.NoError(t, err)
	contentEncoded, err := common.Marshal(contentValue)
	require.NoError(t, err)
	var contentRequest map[string]any
	require.NoError(t, common.Unmarshal(contentEncoded, &contentRequest))
	var contentBody map[string]any
	require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(contentRequest["body"]), &contentBody))
	assert.Equal(t, []any{"https://cdn.example/content-reference.mp4"}, contentBody["video_urls"])
}

func TestJimengSeedanceMegaAIFieldsMapToUpstream(t *testing.T) {
	plugin := loadJimengPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
		"baseUrl":       "https://jimeng.example",
		"apiKey":        "sk-test",
		"upstreamModel": "seedance-2.5-m1",
		"requestBody": map[string]any{
			"prompt":          "海边日落",
			"duration":        5,
			"ratio":           "16:9",
			"resolution":      "720p",
			"referenceVideos": []any{"https://cdn.example/reference.mp4"},
			"referenceImages": []any{"https://cdn.example/reference.png"},
			"referenceAudios": []any{"https://cdn.example/reference.wav"},
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var request map[string]any
	require.NoError(t, common.Unmarshal(encoded, &request))
	var body map[string]any
	require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(request["body"]), &body))
	assert.Equal(t, "16:9", body["aspect_ratio"])
	assert.Equal(t, []any{"https://cdn.example/reference.mp4"}, body["video_urls"])
	assert.Equal(t, []any{"https://cdn.example/reference.png"}, body["image_urls"])
	assert.Equal(t, []any{"https://cdn.example/reference.wav"}, body["audio_urls"])
}

func TestJimengSeedanceOpenAIVideoProtocol(t *testing.T) {
	source, err := builtinplugins.Source("jimeng")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: "jimeng"})
	require.NoError(t, err)

	binding, found := registry.Generation().LookupEndpoint(http.MethodPost, "/v1/videos", "seedance-2.5-m1")
	require.True(t, found)
	assert.Same(t, plugin, binding.Plugin)
	assert.Equal(t, "openai_video", binding.Protocol)

	value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
		"model":         "seedance-2.5-m1",
		"upstreamModel": "seedance-2.5-m1",
		"body": map[string]any{
			"kind": "json",
			"value": map[string]any{
				"model":      "seedance-2.5-m1",
				"prompt":     "a paper boat on a river",
				"seconds":    7,
				"resolution": "1080p",
			},
		},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, common.Unmarshal(encoded, &decoded))
	assert.Equal(t, "submit", decoded["kind"])
	assert.Equal(t, "text_to_video", decoded["action"])
	requestBody, ok := decoded["requestBody"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, float64(7), requestBody["duration"])
	assert.Equal(t, "1080p", requestBody["resolution"])
}

func TestJimengSeedanceResponsesRejectsInvalidDuration(t *testing.T) {
	plugin := loadJimengPlugin(t)
	_, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_responses", "decodeRequest"}, map[string]any{
		"model":         "seedance-2.5",
		"upstreamModel": "seedance-2.5-m1",
		"body": map[string]any{
			"kind": "json",
			"value": map[string]any{
				"model":    "seedance-2.5",
				"input":    "a paper boat on a river",
				"duration": 0,
			},
		},
	})
	require.ErrorContains(t, err, "seconds must be an integer between 1 and 3600")
}

func TestJimengSeedanceAcceptsMegaAIVideoTaskEnvelope(t *testing.T) {
	plugin := loadJimengPlugin(t)
	submitted, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", map[string]any{
		"upstreamModel": "seedance-2.5-m1",
		"requestBody":   map[string]any{"model": "seedance-2.5-m1", "prompt": "a cat"},
	}, map[string]any{
		"body": map[string]any{"id": "video-1", "status": "queued"},
	})
	require.NoError(t, err)
	submittedEncoded, err := common.Marshal(submitted)
	require.NoError(t, err)
	var submittedMap map[string]any
	require.NoError(t, common.Unmarshal(submittedEncoded, &submittedMap))
	assert.Equal(t, "video-1", submittedMap["taskId"])
	state := submittedMap["state"].(map[string]any)
	assert.Equal(t, "openai_video", state["protocol"])

	query, err := plugin.Engine.Call(t.Context(), "buildQueryRequest", map[string]any{
		"baseUrl": "https://newapi.example",
		"apiKey":  "sk-test",
		"taskId":  "video-1",
		"state":   state,
	})
	require.NoError(t, err)
	queryEncoded, err := common.Marshal(query)
	require.NoError(t, err)
	var queryMap map[string]any
	require.NoError(t, common.Unmarshal(queryEncoded, &queryMap))
	assert.Equal(t, "GET", queryMap["method"])
	assert.Equal(t, "https://newapi.example/v1/videos/video-1", queryMap["url"])

	result, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{"state": state}, map[string]any{
		"id":     "video-1",
		"status": "completed",
		"url":    "https://cdn.example/video.mp4",
	})
	require.NoError(t, err)
	resultEncoded, err := common.Marshal(result)
	require.NoError(t, err)
	var resultMap map[string]any
	require.NoError(t, common.Unmarshal(resultEncoded, &resultMap))
	assert.Equal(t, "SUCCESS", resultMap["status"])
	assert.Equal(t, "https://cdn.example/video.mp4", resultMap["url"])

	artifacts, err := plugin.Engine.Call(t.Context(), "listArtifacts", map[string]any{
		"status": "SUCCESS",
		"state":  state,
		"data":   map[string]any{},
	})
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{"key": "video", "type": "video"}}, artifacts)

	content, err := plugin.Engine.Call(t.Context(), "buildContentRequest", map[string]any{
		"artifactKey":    "video",
		"baseUrl":        "https://newapi.example",
		"upstreamTaskId": "video-1",
		"apiKey":         "sk-test",
		"state":          state,
		"clientRequest":  map[string]any{"method": "GET"},
	})
	require.NoError(t, err)
	contentEncoded, err := common.Marshal(content)
	require.NoError(t, err)
	var contentMap map[string]any
	require.NoError(t, common.Unmarshal(contentEncoded, &contentMap))
	assert.Equal(t, "https://newapi.example/v1/videos/video-1/content", contentMap["url"])
}

func TestJimengParseTaskResultUnknownStatus(t *testing.T) {
	plugin := loadJimengPlugin(t)
	value, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{}, map[string]any{
		"code": 10000,
		"data": map[string]any{"status": "weird"},
	})
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var result map[string]any
	require.NoError(t, common.Unmarshal(encoded, &result))
	assert.Equal(t, "UNKNOWN", result["status"])
	assert.Contains(t, common.Interface2String(result["reason"]), "weird")
}
