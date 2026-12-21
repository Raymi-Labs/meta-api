package common

import "strings"

// Keep ambiguous aliases on their existing path. Both the requested and the
// mapped name matter when a compatible API fronts several providers.
func PreserveModelOutput(name string) bool {
	name = strings.ToLower(name)
	for _, family := range []string{"gpt", "codex", "claude", "anthropic", "openai", "dall-e", "sora"} {
		if strings.Contains(name, family) {
			return true
		}
	}
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == ':' || r == '-' || r == '_' }) {
		if part == "o1" || part == "o3" || part == "o4" {
			return true
		}
	}
	return false
}

func HasProviderOutputPolicy(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	for _, prefix := range []string{
		"grok", "deepseek", "gemini", "imagen", "qwen", "qwq", "cosyvoice", "wan", "minimax",
		"moonshot", "kimi", "glm", "doubao", "suno", "mj", "midjourney", "flux", "mistral",
		"llama", "hunyuan", "baichuan", "ernie", "bge", "nova", "yi", "step", "seedance", "kling", "veo", "fish-speech",
	} {
		rest, ok := strings.CutPrefix(name, prefix)
		if ok && (rest == "" || strings.ContainsRune("-_.0123456789", rune(rest[0]))) {
			return true
		}
	}
	return false
}
