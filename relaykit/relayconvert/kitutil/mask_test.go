package kitutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMaskSensitiveInfoPreservesIndexedFieldPaths(t *testing.T) {
	const message = "messages.1.content.0: Invalid `signature` in `thinking` block"
	assert.Equal(t, message, MaskSensitiveInfo(message))

	assert.Equal(t,
		"messages.12.content.3.signature: invalid value from ***.***.***.com",
		MaskSensitiveInfo("messages.12.content.3.signature: invalid value from api.1.example.com"),
	)
	assert.Equal(t,
		"choices.0.message.content: https://***.com/***/***?key=*** (***.***.***.***)",
		MaskSensitiveInfo("choices.0.message.content: https://api.example.com/v1/chat?key=secret (203.0.113.9)"),
	)
	assert.Equal(t,
		"input.0.content.2.text: https://***.content/***",
		MaskSensitiveInfo("input.0.content.2.text: https://messages.1.content/path"),
	)
	assert.Equal(t, "***.***.***.***.com", MaskSensitiveInfo("messages.1.content.example.com"))
	assert.Equal(t, "***.***.name:443", MaskSensitiveInfo("input.1.name:443"))
}
