package service

import (
	"encoding/json"
	"errors"
)

// APIKeyTextTestPayload shares the account probes' fixed inputs. Gateway
// dispatch (including OAuth adaptation) happens after the key's model checks.
func APIKeyTextTestPayload(model, mode string) []byte {
	if mode == AccountTestModeCompact {
		body, _ := json.Marshal(createOpenAICompactProbePayload(model, false))
		return body
	}
	payload := createOpenAIChatCompletionsTestPayload(model, "")
	payload["max_tokens"] = 256
	if mode == "" {
		// Older versions of the panel expect one Chat Completions JSON object.
		payload["stream"] = false
	} else {
		payload["stream_options"] = map[string]bool{"include_usage": true}
	}
	body, _ := json.Marshal(payload)
	return body
}

// APIKeyImageTestPayload selects the same image model families as the gateway.
// Only a native Gemini request puts the model in the path instead of the body.
func APIKeyImageTestPayload(platform, model, prompt string) (body []byte, nativeGemini bool, err error) {
	gemini := isGeminiCompatibleImageModel(model)
	grok := isGrokImageGenerationModel(model)
	if gemini && (platform == PlatformGemini || platform == PlatformAntigravity || platform == PlatformComposite) {
		if !IsSafeGeminiModelPathSegment(model) {
			return nil, false, errors.New("invalid Gemini model")
		}
		return createGeminiImageTestPayload(prompt), true, nil
	}
	openAIImage := (platform == PlatformOpenAI || platform == PlatformComposite) && (IsGPTImageGenerationModel(model) || gemini || grok)
	grokImage := platform == PlatformGrok && grok
	if !openAIImage && !grokImage {
		return nil, false, errors.New("select an image model supported by this group")
	}

	payload := map[string]any{"model": model, "prompt": prompt, "n": 1}
	if grok {
		payload["response_format"] = "b64_json"
	}
	body, _ = json.Marshal(payload)
	return body, false, nil
}
