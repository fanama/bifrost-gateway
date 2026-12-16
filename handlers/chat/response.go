package chat

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"bridge-gateway/application"
	"bridge-gateway/domain"
)

// ChatCompletionResponse is the non-streaming OpenAI chat completion response.
type ChatCompletionResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}

// Choice represents a single completion choice in a ChatCompletionResponse.
type Choice struct {
	Index        int                `json:"index"`
	Message      domain.ChatMessage `json:"message"`
	FinishReason string             `json:"finish_reason"`
}

// Usage reports token usage statistics in a completion response.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// replyMessage rend le dernier tour produit par le modele, appels d'outil
// compris : c'est lui que le client d'agent relit.
func replyMessage(result application.ChatResult) domain.ChatMessage {
	if messages := result.Messages; len(messages) > 0 {
		return messages[len(messages)-1]
	}
	return domain.ChatMessage{Role: "assistant"}
}

// completionFinishReason declare tool_calls quand la reponse porte des appels :
// le client s'en sert pour enchainer sur leur execution plutot que d'afficher
// une reponse vide.
func completionFinishReason(result application.ChatResult) string {
	if result.FinishReason != "" {
		return result.FinishReason
	}
	if len(result.ToolCalls) > 0 {
		return "tool_calls"
	}
	return "stop"
}

func buildCompletionResponse(model string, message domain.ChatMessage, reason string) ChatCompletionResponse {
	promptTokens, completionTokens := estimateTokens(message.Content)
	return ChatCompletionResponse{
		ID:      newCompletionID(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []Choice{
			{
				Index:        0,
				Message:      message,
				FinishReason: reason,
			},
		},
		Usage: Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      promptTokens + completionTokens,
		},
	}
}

func estimateTokens(text string) (prompt, completion int) {
	words := len(strings.Fields(text))
	completion = words/2 + 1
	return completion, completion
}

func buildResponse(req *domain.EnrichedRequest) ChatCompletionResponse {
	content := ""
	if len(req.Messages) > 0 {
		content = "Enriched request processed. Model: " + req.Model
	}

	return ChatCompletionResponse{
		ID:      newCompletionID(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []Choice{
			{
				Index: 0,
				Message: domain.ChatMessage{
					Role:    "assistant",
					Content: content,
				},
				FinishReason: "stop",
			},
		},
		Usage: Usage{
			PromptTokens:     0,
			CompletionTokens: 0,
			TotalTokens:      0,
		},
	}
}

// newCompletionID generates a unique "chatcmpl-<hex>" completion identifier.
func newCompletionID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "chatcmpl-000000000000000000000000"
	}
	return "chatcmpl-" + hex.EncodeToString(b)
}
