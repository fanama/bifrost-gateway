package infrastructure

import (
	"encoding/json"
	"testing"

	"bridge-gateway/domain"
	"bridge-gateway/domain/config"
	"github.com/maximhq/bifrost/core/schemas"
)

func TestToBifrostMessageKeepsToolCallAndResultLink(t *testing.T) {
	call := domain.ChatMessage{
		Role:    "assistant",
		Content: "",
		ToolCalls: []domain.ToolCall{{
			ID:       "call_1",
			Type:     "function",
			Function: domain.ToolCallFunction{Name: "read_file", Arguments: `{"path":"a"}`},
		}},
	}
	converted := toBifrostMessage(call)
	if converted.ChatAssistantMessage == nil || len(converted.ChatAssistantMessage.ToolCalls) != 1 {
		t.Fatalf("tool calls not mapped: %+v", converted)
	}
	if converted.Content != nil {
		t.Errorf("empty content should stay null next to a tool call")
	}

	result := toBifrostMessage(domain.ChatMessage{Role: "tool", ToolCallID: "call_1", Content: "ok"})
	if result.ChatToolMessage == nil || result.ChatToolMessage.ToolCallID == nil || *result.ChatToolMessage.ToolCallID != "call_1" {
		t.Fatalf("tool result not linked: %+v", result)
	}
}

func TestToBifrostToolsKeepsParameterSchema(t *testing.T) {
	raw := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)
	tools := toBifrostTools([]config.ToolDefinition{{
		Type:     "function",
		Function: config.ToolFunction{Name: "read_file", Description: "Lit un fichier", Parameters: raw},
	}})
	if len(tools) != 1 || tools[0].Function == nil || tools[0].Function.Parameters == nil {
		t.Fatalf("tool not mapped: %+v", tools)
	}
	if tools[0].Function.Name != "read_file" || len(tools[0].Function.Parameters.Required) != 1 {
		t.Errorf("tool definition altered: %+v", tools[0].Function)
	}
}

func TestExtractAssistantToolCalls(t *testing.T) {
	name := "read_file"
	id := "call_1"
	callType := "function"
	resp := &schemas.BifrostChatResponse{Choices: []schemas.BifrostResponseChoice{{
		ChatNonStreamResponseChoice: &schemas.ChatNonStreamResponseChoice{
			Message: &schemas.ChatMessage{
				ChatAssistantMessage: &schemas.ChatAssistantMessage{
					ToolCalls: []schemas.ChatAssistantMessageToolCall{{
						ID:       &id,
						Type:     &callType,
						Function: schemas.ChatAssistantMessageToolCallFunction{Name: &name, Arguments: `{"path":"a"}`},
					}},
				},
			},
		},
	}}}

	calls := ExtractAssistantToolCalls(resp)
	if len(calls) != 1 || calls[0].ID != "call_1" || calls[0].Function.Name != "read_file" {
		t.Fatalf("tool calls not extracted: %+v", calls)
	}
	if calls[0].Function.Arguments != `{"path":"a"}` {
		t.Errorf("arguments altered: %s", calls[0].Function.Arguments)
	}
}
