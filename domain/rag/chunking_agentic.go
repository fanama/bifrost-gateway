package rag

import (
	"encoding/json"
	"strings"

	"bridge-gateway/domain/errs"
)

// AgenticMaxChars bounds one document window sent to the chat model.
const AgenticMaxChars = 6000

const agenticSystem = "You split documents for retrieval-augmented generation. " +
	"Preserve the author's wording and the coherence of each passage: never cut a " +
	"clause or an argument in two. Reply with a JSON array of strings and nothing " +
	"else: no prose, no Markdown fence, no explanation."

// AgenticWindows groups paragraphs into windows no longer than maxChars so one
// request never exceeds the model context.
func AgenticWindows(text string, maxChars int) []string {
	if maxChars < 1 {
		maxChars = AgenticMaxChars
	}
	var windows []string
	current := ""
	for _, raw := range strings.Split(text, "\n\n") {
		paragraph := strings.TrimSpace(raw)
		if paragraph == "" {
			continue
		}
		candidate := paragraph
		if current != "" {
			candidate = current + "\n\n" + paragraph
		}
		if current != "" && len([]rune(candidate)) > maxChars {
			windows = append(windows, current)
			current = paragraph
			continue
		}
		current = candidate
	}
	if current != "" {
		windows = append(windows, current)
	}
	return windows
}

// AgenticPrompt builds the system/user pair asking the model to split one
// window into passages of at most size characters.
func AgenticPrompt(window string, size int) (string, string) {
	user := "Split the document below into passages of at most " +
		strings.TrimSpace(jsonNumber(size)) + " characters each. " +
		"Keep every sentence, in order, and do not invent text.\n\n" +
		"DOCUMENT\n" + window + "\nEND DOCUMENT"
	return agenticSystem, user
}

func jsonNumber(value int) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

// ParseAgenticChunks reads the JSON array of passages out of the model reply,
// tolerating a Markdown fence around it.
func ParseAgenticChunks(answer string) ([]string, error) {
	cleaned := stripFence(strings.TrimSpace(answer))
	start := strings.Index(cleaned, "[")
	end := strings.LastIndex(cleaned, "]")
	if start < 0 || end <= start {
		return nil, agenticError("agentic chunking expected a JSON array of passages")
	}
	var parsed []string
	if err := json.Unmarshal([]byte(cleaned[start:end+1]), &parsed); err != nil {
		return nil, agenticError("agentic chunking returned invalid JSON")
	}
	var pieces []string
	for _, item := range parsed {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			pieces = append(pieces, trimmed)
		}
	}
	if len(pieces) == 0 {
		return nil, agenticError("agentic chunking returned no passage")
	}
	return pieces, nil
}

func stripFence(text string) string {
	if !strings.HasPrefix(text, "```") {
		return text
	}
	_, rest, found := strings.Cut(text, "\n")
	if !found {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "```"))
}

func agenticError(reason string) error {
	return &errs.InvalidRequestError{Param: "chunking", Reason: reason}
}
