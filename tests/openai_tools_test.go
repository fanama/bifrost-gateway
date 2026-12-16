package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bridge-gateway/domain"
)

// toolStubProvider retient ce que le bridge lui envoie et rend la reponse
// preparee : le contrat HTTP des outils se verifie donc sans appel reseau.
type toolStubProvider struct {
	received domain.ChatConfig
	messages []domain.ChatMessage
	reply    domain.LLMResult
}

func (s *toolStubProvider) Chat(_ context.Context, cfg *domain.ChatConfig, messages []domain.ChatMessage) (domain.LLMResult, error) {
	s.received = *cfg
	s.messages = append([]domain.ChatMessage(nil), messages...)
	return s.reply, nil
}

func (s *toolStubProvider) ChatStream(context.Context, *domain.ChatConfig, []domain.ChatMessage) (<-chan domain.StreamEvent, error) {
	out := make(chan domain.StreamEvent, 2)
	out <- domain.StreamEvent{ToolCalls: []domain.ToolCallDelta{{
		Index:     0,
		ID:        "call_2",
		Type:      "function",
		Name:      "read_file",
		Arguments: `{"path":"b"}`,
	}}}
	out <- domain.StreamEvent{Done: true, Model: "stub-model"}
	close(out)
	return out, nil
}

// toolConversation est un tour d'agent complet : le modele a demande un outil,
// le client a rendu son resultat, puis l'utilisateur relance.
func toolConversation() map[string]any {
	return map[string]any{
		"model": "gemma4:e4b",
		"messages": []map[string]any{
			{"role": "user", "content": "lis le fichier a"},
			{"role": "assistant", "content": "", "tool_calls": []map[string]any{{
				"id":   "call_1",
				"type": "function",
				"function": map[string]any{
					"name":      "read_file",
					"arguments": `{"path":"a"}`,
				},
			}}},
			{"role": "tool", "tool_call_id": "call_1", "content": "contenu de a"},
			{"role": "user", "content": "continue"},
		},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name":        "read_file",
				"description": "Lit un fichier",
				"parameters": map[string]any{
					"type":       "object",
					"properties": map[string]any{"path": map[string]any{"type": "string"}},
					"required":   []string{"path"},
				},
			},
		}},
		"tool_choice": "auto",
	}
}

func TestChatCompletionForwardsToolsAndToolMessages(t *testing.T) {
	provider := &toolStubProvider{reply: domain.LLMResult{Model: "stub-model", Content: "ok"}}
	mux, secret := newMuxWithProvider(t, "", provider)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request(t, http.MethodPost, "/v1/chat/completions", secret, toolConversation()))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body)
	}

	if len(provider.received.Tools) != 1 || provider.received.Tools[0].Function.Name != "read_file" {
		t.Fatalf("tools not forwarded: %+v", provider.received.Tools)
	}
	if got := string(provider.received.Tools[0].Function.Parameters); !strings.Contains(got, `"path"`) {
		t.Errorf("parameter schema altered: %s", got)
	}
	if string(provider.received.ToolChoice) != `"auto"` {
		t.Errorf("tool_choice = %s, want \"auto\"", provider.received.ToolChoice)
	}
	if len(provider.messages) != 4 {
		t.Fatalf("messages = %d, want 4: %+v", len(provider.messages), provider.messages)
	}
	if assistant := provider.messages[1]; len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].Function.Name != "read_file" {
		t.Errorf("assistant tool call lost: %+v", assistant)
	}
	if toolMessage := provider.messages[2]; toolMessage.Role != "tool" || toolMessage.ToolCallID != "call_1" {
		t.Errorf("tool result lost: %+v", toolMessage)
	}
}

func TestChatCompletionReturnsToolCalls(t *testing.T) {
	provider := &toolStubProvider{reply: domain.LLMResult{
		Model: "stub-model",
		ToolCalls: []domain.ToolCall{{
			ID:       "call_2",
			Type:     "function",
			Function: domain.ToolCallFunction{Name: "read_file", Arguments: `{"path":"b"}`},
		}},
		FinishReason: "tool_calls",
	}}
	mux, secret := newMuxWithProvider(t, "", provider)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request(t, http.MethodPost, "/v1/chat/completions", secret, chatBody("lis b")))

	var resp struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, rec.Body)
	}
	if len(resp.Choices) != 1 || len(resp.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("tool_calls missing: %s", rec.Body)
	}
	call := resp.Choices[0].Message.ToolCalls[0]
	if call.ID != "call_2" || call.Function.Name != "read_file" || call.Function.Arguments != `{"path":"b"}` {
		t.Errorf("tool call altered: %+v", call)
	}
	if resp.Choices[0].FinishReason != "tool_calls" {
		t.Errorf("finish_reason = %q, want tool_calls", resp.Choices[0].FinishReason)
	}
}

func TestChatCompletionStreamsToolCallDeltas(t *testing.T) {
	provider := &toolStubProvider{reply: domain.LLMResult{Model: "stub-model"}}
	mux, secret := newMuxWithProvider(t, "", provider)

	body := chatBody("lis b")
	body["stream"] = true
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request(t, http.MethodPost, "/v1/chat/completions", secret, body))

	streamed := rec.Body.String()
	if !strings.Contains(streamed, `"tool_calls"`) || !strings.Contains(streamed, `"name":"read_file"`) {
		t.Fatalf("tool call delta not streamed: %s", streamed)
	}
	if !strings.Contains(streamed, `"finish_reason":"tool_calls"`) {
		t.Errorf("stream finish_reason is not tool_calls: %s", streamed)
	}
	if !strings.Contains(streamed, "data: [DONE]") {
		t.Errorf("stream not terminated: %s", streamed)
	}
}
