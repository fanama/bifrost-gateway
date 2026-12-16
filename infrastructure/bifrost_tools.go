package infrastructure

import (
	"encoding/json"

	"bridge-gateway/domain"
	"bridge-gateway/domain/config"
	"github.com/maximhq/bifrost/core/schemas"
)

// Ce fichier isole la traduction des outils, dans les deux sens : definitions
// envoyees au provider, appels et fragments d'appel rendus au client. Le reste
// de la conversion chat vit dans bifrost_convert.go.

// toBifrostMessage traduit un tour, y compris le lien entre un appel d'outil et
// son resultat. Un assistant qui appelle un outil sans texte garde un contenu
// nul : certains providers refusent une chaine vide accompagnee d'appels.
func toBifrostMessage(m domain.ChatMessage) schemas.ChatMessage {
	msg := schemas.ChatMessage{Role: schemas.ChatMessageRole(m.Role)}
	if m.Content != "" || len(m.ToolCalls) == 0 {
		content := m.Content
		msg.Content = &schemas.ChatMessageContent{ContentStr: &content}
	}
	if m.Name != "" {
		name := m.Name
		msg.Name = &name
	}
	if len(m.ToolCalls) > 0 {
		msg.ChatAssistantMessage = &schemas.ChatAssistantMessage{ToolCalls: toBifrostToolCalls(m.ToolCalls)}
	}
	if m.Role == "tool" && m.ToolCallID != "" {
		id := m.ToolCallID
		msg.ChatToolMessage = &schemas.ChatToolMessage{ToolCallID: &id}
	}
	return msg
}

func toBifrostToolCalls(calls []domain.ToolCall) []schemas.ChatAssistantMessageToolCall {
	out := make([]schemas.ChatAssistantMessageToolCall, 0, len(calls))
	for i, call := range calls {
		name := call.Function.Name
		callType := call.Type
		if callType == "" {
			callType = string(schemas.ChatToolTypeFunction)
		}
		converted := schemas.ChatAssistantMessageToolCall{
			Index: uint16(i),
			Type:  &callType,
			Function: schemas.ChatAssistantMessageToolCallFunction{
				Name:      &name,
				Arguments: call.Function.Arguments,
			},
		}
		if call.ID != "" {
			id := call.ID
			converted.ID = &id
		}
		out = append(out, converted)
	}
	return out
}

// toBifrostTools traduit les definitions d'outils en conservant le JSON Schema
// tel quel : il vient du client et doit atteindre le provider sans reecriture.
func toBifrostTools(definitions []config.ToolDefinition) []schemas.ChatTool {
	if len(definitions) == 0 {
		return nil
	}
	out := make([]schemas.ChatTool, 0, len(definitions))
	for _, definition := range definitions {
		toolType := definition.Type
		if toolType == "" {
			toolType = string(schemas.ChatToolTypeFunction)
		}
		function := &schemas.ChatToolFunction{Name: definition.Function.Name, Strict: definition.Function.Strict}
		if definition.Function.Description != "" {
			description := definition.Function.Description
			function.Description = &description
		}
		if len(definition.Function.Parameters) > 0 {
			var parameters schemas.ToolFunctionParameters
			if err := schemas.Unmarshal(definition.Function.Parameters, &parameters); err == nil {
				function.Parameters = &parameters
			}
		}
		out = append(out, schemas.ChatTool{Type: schemas.ChatToolType(toolType), Function: function})
	}
	return out
}

// toBifrostToolChoice accepte les deux formes du protocole : la chaine ("auto",
// "none", "required") et l'objet qui designe une fonction precise.
func toBifrostToolChoice(raw json.RawMessage) *schemas.ChatToolChoice {
	if len(raw) == 0 {
		return nil
	}
	var choice string
	if err := json.Unmarshal(raw, &choice); err == nil {
		return &schemas.ChatToolChoice{ChatToolChoiceStr: &choice}
	}
	var structured schemas.ChatToolChoiceStruct
	if err := schemas.Unmarshal(raw, &structured); err != nil {
		return nil
	}
	return &schemas.ChatToolChoice{ChatToolChoiceStruct: &structured}
}

// ExtractAssistantToolCalls rend les appels d'outil demandes par le modele.
func ExtractAssistantToolCalls(resp *schemas.BifrostChatResponse) []domain.ToolCall {
	if resp == nil || len(resp.Choices) == 0 {
		return nil
	}
	choice := resp.Choices[0].ChatNonStreamResponseChoice
	if choice == nil || choice.Message == nil || choice.Message.ChatAssistantMessage == nil {
		return nil
	}
	calls := choice.Message.ChatAssistantMessage.ToolCalls
	out := make([]domain.ToolCall, 0, len(calls))
	for _, call := range calls {
		converted := domain.ToolCall{Function: domain.ToolCallFunction{Arguments: call.Function.Arguments}}
		if call.Function.Name != nil {
			converted.Function.Name = *call.Function.Name
		}
		if call.ID != nil {
			converted.ID = *call.ID
		}
		if call.Type != nil {
			converted.Type = *call.Type
		}
		out = append(out, converted)
	}
	return out
}

// ExtractFinishReason reprend l'arret annonce par le provider.
func ExtractFinishReason(resp *schemas.BifrostChatResponse) string {
	if resp == nil || len(resp.Choices) == 0 || resp.Choices[0].FinishReason == nil {
		return ""
	}
	return *resp.Choices[0].FinishReason
}

// streamChunkToolCalls convertit les fragments d'appel d'outil. Les providers
// envoient le nom puis les arguments par morceaux, chacun etiquete par son index.
func streamChunkToolCalls(chunk *schemas.BifrostStreamChunk) []domain.ToolCallDelta {
	choice := streamChoice(chunk)
	if choice == nil || len(choice.Delta.ToolCalls) == 0 {
		return nil
	}
	out := make([]domain.ToolCallDelta, 0, len(choice.Delta.ToolCalls))
	for _, call := range choice.Delta.ToolCalls {
		delta := domain.ToolCallDelta{Index: int(call.Index), Arguments: call.Function.Arguments}
		if call.ID != nil {
			delta.ID = *call.ID
		}
		if call.Type != nil {
			delta.Type = *call.Type
		}
		if call.Function.Name != nil {
			delta.Name = *call.Function.Name
		}
		out = append(out, delta)
	}
	return out
}
