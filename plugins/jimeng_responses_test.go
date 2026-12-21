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
	taskData, ok := submit["taskData"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "jimeng_vgfm_i2v_l20", taskData["req_key"])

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
	assert.Equal(t, "https://jimeng.example/jimeng/?Action=CVSync2AsyncGetResult&Version=2022-08-31", query["url"])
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

// Jimeng's Bearer API takes the bodies of the signed actions:
// submit_task_v2 creates a task, get_result_v2 reads one by req_key and
// task_id.
func TestJimengBearerAPIDecoders(t *testing.T) {
	plugin := loadJimengPlugin(t)
	decode := func(member string, body any) (map[string]any, error) {
		value, err := plugin.Engine.CallPath(t.Context(), "native", []string{member}, map[string]any{"body": map[string]any{"kind": "json", "value": body}})
		if err != nil {
			return nil, err
		}
		encoded, err := common.Marshal(value)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, common.Unmarshal(encoded, &decoded))
		return decoded, nil
	}

	submit, err := decode("submitTask", map[string]any{"req_key": "jimeng_ti2v_v30_pro", "prompt": "a cat", "image_urls": []any{"https://cdn.example/a.png"}})
	require.NoError(t, err)
	assert.Equal(t, "submit", submit["kind"])
	assert.Equal(t, "jimeng_ti2v_v30_pro", submit["model"])
	assert.Equal(t, "image_to_video", submit["action"])
	query, err := decode("getResult", map[string]any{"req_key": "jimeng_ti2v_v30_pro", "task_id": "task_pub"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"kind": "query", "taskIds": []any{"task_pub"}}, query)
	for _, body := range []map[string]any{{"task_id": "task_pub"}, {"req_key": "", "task_id": "task_pub"}} {
		_, err = decode("getResult", body)
		require.ErrorContains(t, err, "req_key is required")
	}
	_, err = decode("getResult", map[string]any{"req_key": "jimeng_ti2v_v30_pro"})
	require.ErrorContains(t, err, "task_id is required")
	_, err = plugin.Engine.CallPath(t.Context(), "native", []string{"submitTask"}, map[string]any{"body": map[string]any{"kind": "multipart"}})
	require.ErrorContains(t, err, "JSON body required")
}

// The Bearer API sends Jimeng's own body as is and answers with Jimeng's
// own replies: no shorthands, no gateway fields, Jimeng's statuses.
func TestJimengNativeBodiesAndReplies(t *testing.T) {
	plugin := loadJimengPlugin(t)
	call := func(path []string, args ...any) (map[string]any, error) {
		value, err := plugin.Engine.CallPath(t.Context(), path[0], path[1:], args...)
		if err != nil {
			return nil, err
		}
		encoded, err := common.Marshal(value)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, common.Unmarshal(encoded, &decoded))
		return decoded, nil
	}
	jsonBody := func(body any) map[string]any {
		return map[string]any{"body": map[string]any{"kind": "json", "value": body}}
	}

	t.Run("submit sends the client's body with the channel's req_key", func(t *testing.T) {
		client := map[string]any{"req_key": "jimeng_vgfm_t2v_l20", "prompt": "a cat", "image_urls": []any{"https://cdn.example/a.png"}, "aspect_ratio": "9:21"}
		intent, err := call([]string{"native", "submitTask"}, jsonBody(client))
		require.NoError(t, err)
		driver := map[string]any{"model": "jimeng_vgfm_t2v_l20", "upstreamModel": "jimeng_vgfm_t2v_l20", "requestBody": intent["requestBody"], "baseUrl": "https://gw.example", "apiKey": "token", "upstream": map[string]any{"kind": "new_api"}}
		descriptor, err := call([]string{"buildSubmitRequest"}, driver)
		require.NoError(t, err)
		var sent map[string]any
		require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(descriptor["body"]), &sent))
		assert.Equal(t, client, sent, "no seed is added and an image does not switch the req_key")
		assert.Equal(t, "https://gw.example/jimeng/api/common/v3/submit_task_v2", descriptor["url"])
		facts, err := call([]string{"extractUsage"}, driver)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"seconds": float64(5), "product": "s2_pro"}, facts)

		parsed, err := call([]string{"parseSubmitResponse"}, driver, map[string]any{"body": map[string]any{"code": 10000, "data": map[string]any{"task_id": "t1"}, "message": "Success"}})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"code": float64(10000), "data": map[string]any{"task_id": "t1"}, "message": "Success"}, parsed["taskData"], "the reply is not given a req_key")
		assert.Equal(t, map[string]any{"req_key": "jimeng_vgfm_t2v_l20", "gatewayRoute": "bearer"}, parsed["state"])
		query, err := call([]string{"buildQueryRequest"}, map[string]any{
			"taskId": "t1", "baseUrl": "https://gw.example", "apiKey": "token", "upstream": driver["upstream"], "state": parsed["state"],
		})
		require.NoError(t, err)
		assert.Equal(t, "https://gw.example/jimeng/api/common/v3/get_result_v2", query["url"])
	})

	t.Run("legacy Seedance action preserves reference video and its billed usage", func(t *testing.T) {
		native := jsonBody(map[string]any{
			"req_key": "seedance-2.5-m1", "duration": 7, "resolution": "1080p", "video_urls": []any{"https://cdn.example/ref.mp4"},
		})
		native["query"] = map[string]any{"Action": []any{"CVSync2AsyncSubmitTask"}}
		intent, err := call([]string{"native", "decodeLegacyAction"}, native)
		require.NoError(t, err)
		driver := map[string]any{
			"upstreamModel": "seedance-2.5-m1", "requestBody": intent["requestBody"],
			"baseUrl": "https://gw.example", "apiKey": "sk-test", "upstream": map[string]any{"kind": "new_api"},
		}
		descriptor, err := call([]string{"buildSubmitRequest"}, driver)
		require.NoError(t, err)
		assert.Equal(t, "https://gw.example/jimeng/?Action=CVSync2AsyncSubmitTask&Version=2022-08-31", descriptor["url"])
		var sent map[string]any
		require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(descriptor["body"]), &sent))
		assert.Equal(t, "seedance-2.5-m1", sent["req_key"])
		assert.Equal(t, float64(7), sent["duration"])
		assert.Equal(t, "1080p", sent["resolution"])
		assert.Equal(t, []any{"https://cdn.example/ref.mp4"}, sent["video_urls"])
		facts, err := call([]string{"extractUsage"}, driver)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{
			"seconds": float64(7), "input_video_seconds": float64(30), "resolution": "1080p", "video_input": "video",
		}, facts)
	})

	for _, tc := range []struct {
		protocol string
		input    map[string]any
	}{
		{"openai_video", map[string]any{"prompt": "a cat"}},
		{"openai_responses", map[string]any{"input": "a cat"}},
	} {
		t.Run(tc.protocol+" keeps sending ordinary jobs to the legacy gateway", func(t *testing.T) {
			const model = "jimeng_vgfm_t2v_l20"
			tc.input["model"] = model
			input := jsonBody(tc.input)
			input["model"], input["upstreamModel"] = model, model
			intent, err := call([]string{"protocols", tc.protocol, "decodeRequest"}, input)
			require.NoError(t, err)
			driver := map[string]any{
				"upstreamModel": model, "requestBody": intent["requestBody"],
				"baseUrl": "https://gw.example", "apiKey": "sk-test", "upstream": map[string]any{"kind": "new_api"},
			}
			descriptor, err := call([]string{"buildSubmitRequest"}, driver)
			require.NoError(t, err)
			assert.Equal(t, "https://gw.example/jimeng/?Action=CVSync2AsyncSubmitTask&Version=2022-08-31", descriptor["url"])

			parsed, err := call([]string{"parseSubmitResponse"}, driver, map[string]any{"body": map[string]any{
				"code": 10000, "data": map[string]any{"task_id": "t1"},
			}})
			require.NoError(t, err)
			assert.Equal(t, map[string]any{"req_key": model, "gatewayRoute": "action"}, parsed["state"])

			query, err := call([]string{"buildQueryRequest"}, map[string]any{
				"taskId": "t1", "baseUrl": driver["baseUrl"], "apiKey": driver["apiKey"], "upstream": driver["upstream"], "state": parsed["state"],
			})
			require.NoError(t, err)
			assert.Equal(t, "https://gw.example/jimeng/?Action=CVSync2AsyncGetResult&Version=2022-08-31", query["url"])
		})
	}

	t.Run("a gateway task from before plugin state still polls the legacy route", func(t *testing.T) {
		query, err := call([]string{"buildQueryRequest"}, map[string]any{
			"taskId": "t1", "baseUrl": "https://gw.example", "apiKey": "sk-test", "action": "image_to_video",
		})
		require.NoError(t, err)
		assert.Equal(t, "https://gw.example/jimeng/?Action=CVSync2AsyncGetResult&Version=2022-08-31", query["url"])
		var payload map[string]any
		require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(query["body"]), &payload))
		assert.Equal(t, map[string]any{"task_id": "t1", "req_key": "jimeng_vgfm_i2v_l20"}, payload)
	})

	for _, tc := range []struct {
		name    string
		member  string
		body    map[string]any
		wantErr string
	}{
		{"req_key is required", "submitTask", map[string]any{"prompt": "a cat"}, "req_key is required"},
		{"live query settings", "getResult", map[string]any{"req_key": "jimeng_t2v_v30", "task_id": "task_pub", "req_json": "{}"}, "req_json is not supported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := call([]string{"native", tc.member}, jsonBody(tc.body))
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

	// Jimeng reports no usage, so a req_key the plugin cannot price is
	// refused before it is sent, however the request named it.
	for _, tc := range []struct {
		name          string
		decoder       []string
		input         map[string]any
		upstreamModel string
	}{
		{"a channel maps a native body to it", []string{"native", "submitTask"}, jsonBody(map[string]any{"req_key": "jimeng_vgfm_t2v_l20", "prompt": "a cat"}), "jimeng_unknown_model"},
		{"host protocol metadata names it", []string{"protocols", "openai_video", "decodeRequest"}, map[string]any{"model": "jimeng_vgfm_t2v_l20", "body": map[string]any{"kind": "json",
			"value": map[string]any{"model": "jimeng_vgfm_t2v_l20", "prompt": "a cat", "metadata": map[string]any{"req_key": "jimeng_unknown_model"}}}}, "jimeng_vgfm_t2v_l20"},
	} {
		t.Run("unknown req_key: "+tc.name, func(t *testing.T) {
			intent, err := call(tc.decoder, tc.input)
			require.NoError(t, err)
			_, err = call([]string{"buildSubmitRequest"}, map[string]any{"model": "jimeng_vgfm_t2v_l20", "upstreamModel": tc.upstreamModel, "requestBody": intent["requestBody"],
				"baseUrl": "https://gw.example", "apiKey": "token", "upstream": map[string]any{"kind": "new_api"}})
			require.ErrorContains(t, err, "unsupported req_key jimeng_unknown_model")
		})
	}

	// Jimeng checks its own fields; image and images reach it as sent.
	t.Run("fields Jimeng does not document go as sent", func(t *testing.T) {
		client := map[string]any{"req_key": "jimeng_t2v_v30", "prompt": "a cat", "image": "https://cdn.example/a.png", "images": []any{"https://cdn.example/b.png"}}
		intent, err := call([]string{"native", "submitTask"}, jsonBody(client))
		require.NoError(t, err)
		driver := map[string]any{"model": "jimeng_t2v_v30", "upstreamModel": "jimeng_t2v_v30", "requestBody": intent["requestBody"], "baseUrl": "https://gw.example", "apiKey": "token", "upstream": map[string]any{"kind": "new_api"}}
		descriptor, err := call([]string{"buildSubmitRequest"}, driver)
		require.NoError(t, err)
		var sent map[string]any
		require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(descriptor["body"]), &sent))
		assert.Equal(t, client, sent)
		facts, err := call([]string{"extractUsage"}, driver)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"seconds": float64(5), "product": "v30_720p"}, facts)
	})

	// A /v1/videos client cannot pass a body off as a native one.
	t.Run("a vendorBody field is not a native body", func(t *testing.T) {
		intent, err := call([]string{"protocols", "openai_video", "decodeRequest"}, map[string]any{"model": "jimeng_t2v_v30", "body": map[string]any{"kind": "json",
			"value": map[string]any{"model": "jimeng_t2v_v30", "prompt": "a cat", "vendorBody": map[string]any{"prompt": "x", "callback_url": "https://client.example/hook"}}}})
		require.NoError(t, err)
		descriptor, err := call([]string{"buildSubmitRequest"}, map[string]any{"model": "jimeng_t2v_v30", "upstreamModel": "jimeng_t2v_v30", "requestBody": intent["requestBody"],
			"baseUrl": "https://gw.example", "apiKey": "token", "upstream": map[string]any{"kind": "new_api"}})
		require.NoError(t, err)
		var sent map[string]any
		require.NoError(t, common.UnmarshalJsonStr(common.Interface2String(descriptor["body"]), &sent))
		assert.Equal(t, "a cat", sent["prompt"])
		assert.NotContains(t, sent, "callback_url")
	})

	t.Run("frames bill five or ten seconds", func(t *testing.T) {
		intent, err := call([]string{"native", "submitTask"}, jsonBody(map[string]any{"req_key": "jimeng_t2v_v30_1080p", "prompt": "a cat", "frames": 241}))
		require.NoError(t, err)
		facts, err := call([]string{"extractUsage"}, map[string]any{"upstreamModel": "jimeng_t2v_v30_1080p", "requestBody": intent["requestBody"]})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"seconds": float64(10), "product": "v30_1080p"}, facts)
		intent, err = call([]string{"native", "submitTask"}, jsonBody(map[string]any{"req_key": "jimeng_t2v_v30", "prompt": "a cat", "frames": 200}))
		require.NoError(t, err)
		_, err = call([]string{"extractUsage"}, map[string]any{"upstreamModel": "jimeng_t2v_v30", "requestBody": intent["requestBody"]})
		require.ErrorContains(t, err, "frames must be 121 or 241")
	})

	t.Run("statuses", func(t *testing.T) {
		for status, want := range map[string]string{"in_queue": "QUEUED", "generating": "IN_PROGRESS", "done": "SUCCESS", "not_found": "FAILURE", "expired": "FAILURE"} {
			result, err := call([]string{"parseTaskResult"}, map[string]any{}, map[string]any{"code": 10000, "data": map[string]any{"status": status}})
			require.NoError(t, err)
			assert.Equal(t, want, result["status"], status)
		}
	})

	t.Run("query replies", func(t *testing.T) {
		created := map[string]any{"code": float64(10000), "data": map[string]any{"task_id": "task_pub"}, "message": "Success", "request_id": "r1"}
		reply, err := call([]string{"native", "taskResult"}, map[string]any{}, []any{map[string]any{"task_id": "task_pub", "status": "SUBMITTED", "data": created}})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"code": float64(10000), "data": map[string]any{"status": "in_queue"}, "message": "Success", "request_id": "r1"}, reply)

		generating := map[string]any{"code": float64(10000), "data": map[string]any{"status": "generating"}, "message": "Success", "request_id": "r2"}
		reply, err = call([]string{"native", "taskResult"}, map[string]any{}, map[string]any{"task_id": "task_pub", "status": "FAILURE", "fail_reason": "task timed out", "data": generating})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"code": float64(50500), "status": float64(50500), "data": nil, "message": "task timed out", "request_id": "r2"}, reply)

		rejected := map[string]any{"code": float64(50413), "data": nil, "message": "Post Text Risk Not Pass", "request_id": "r3", "status": float64(50413)}
		reply, err = call([]string{"native", "taskResult"}, map[string]any{}, map[string]any{"task_id": "task_pub", "status": "FAILURE", "fail_reason": "Post Text Risk Not Pass", "data": rejected})
		require.NoError(t, err)
		assert.Equal(t, rejected, reply, "Jimeng's own error keeps data null")

		missing, err := call([]string{"native", "error"}, map[string]any{"path": "/api/common/v3/get_result_v2"}, map[string]any{"httpStatus": 404, "message": "Task not found", "requestId": "r4"})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"__status": float64(200), "__body": map[string]any{
			"code": float64(10000), "data": map[string]any{"status": "not_found"}, "message": "Success", "request_id": "r4", "status": float64(10000),
		}}, missing)
		invalid, err := call([]string{"native", "error"}, map[string]any{"path": "/api/common/v3/submit_task_v2"}, map[string]any{"httpStatus": 400, "message": "req_key is required", "requestId": "r5"})
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"code": float64(50200), "data": nil, "message": "req_key is required", "request_id": "r5", "status": float64(50200)}, invalid)
	})
}
