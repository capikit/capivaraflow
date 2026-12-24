package llm

import "strings"

// notChat are words in the names of models that do not hold a conversation
// (embeddings, speech, pictures, filters, code completion): a hosted
// catalogue lists them next to the chat models.
var notChat = []string{
	"embed", "rerank", "guard", "safety", "moderation", "pii", "gliner", "detector",
	"whisper", "tts", "asr", "speech", "audio", "parakeet", "canary", "riva", "transcribe", "realtime",
	"image", "dall-e", "sora", "diffusion", "flux", "clip", "ocr", "parse", "cosmos", "synthetic",
	"starcoder", "codegemma", "translate", "retriev", "bge", "e5", "esm", "molmim", "protein",
	"computer-use", "robotics", "-live", "nano-banana", "models/deep-research", "lyria", "genie-", "models/aqa",
}

// preferred orders model families for a first choice: general chat models
// that call tools, the more capable first. A name matches when it contains
// the word.
var preferred = []string{
	"nemotron", "gpt-5", "gpt-4.1", "gpt-4o", "kimi", "qwen", "deepseek", "glm", "minimax",
	"llama-4", "llama-3.3", "llama", "mistral", "gemini-flash-latest", "gemma", "gpt",
}

// PickModel chooses a chat model from a catalogue for a person who chose
// none: the first of the preferred families, else the first that is not
// clearly something other than a chat model. Empty when nothing fits. The
// list is expected sorted, so the choice is the same on every call.
func PickModel(models []string) string {
	chat := ChatModels(models)
	for _, fam := range preferred {
		for _, m := range chat {
			if strings.Contains(strings.ToLower(m), fam) {
				return m
			}
		}
	}
	if len(chat) > 0 {
		return chat[0]
	}
	return ""
}

// ChatModels leaves out of a catalogue the models that clearly do not hold
// a conversation, so a list to choose from shows only what can answer.
func ChatModels(models []string) []string {
	chat := make([]string, 0, len(models))
	for _, m := range models {
		low := strings.ToLower(m)
		ok := true
		for _, w := range notChat {
			if strings.Contains(low, w) {
				ok = false
				break
			}
		}
		if ok {
			chat = append(chat, m)
		}
	}
	return chat
}
