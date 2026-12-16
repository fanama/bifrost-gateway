package infrastructure

import (
	"strings"

	"bridge-gateway/domain"
	"github.com/maximhq/bifrost/core/schemas"
)

// Ce fichier regroupe les conversions entre le domaine et le SDK Bifrost, afin
// que les adaptateurs (BifrostLLMProvider, routeur) partagent exactement les
// memes payloads et les memes lectures de reponse.

func toDomainEmbeddingResponse(resp *schemas.BifrostEmbeddingResponse, defaultModel string) *domain.EmbeddingResponse {
	if resp == nil {
		return &domain.EmbeddingResponse{
			Object: "list",
			Model:  defaultModel,
		}
	}
	model := resp.Model
	if model == "" {
		model = defaultModel
	}
	obj := resp.Object
	if obj == "" {
		obj = "list"
	}
	return &domain.EmbeddingResponse{
		Object: obj,
		Data:   toDomainEmbeddingItems(resp.Data),
		Model:  model,
		Usage:  toDomainEmbeddingUsage(resp.Usage),
	}
}

func toDomainEmbeddingItems(data []schemas.EmbeddingData) []domain.EmbeddingItem {
	items := make([]domain.EmbeddingItem, len(data))
	for i, d := range data {
		itemObj := d.Object
		if itemObj == "" {
			itemObj = "embedding"
		}
		items[i] = domain.EmbeddingItem{
			Index:        d.Index,
			Object:       itemObj,
			Embedding:    d.Embedding.EmbeddingArray,
			EmbeddingStr: d.Embedding.EmbeddingStr,
		}
	}
	return items
}

func toDomainEmbeddingUsage(usage *schemas.BifrostLLMUsage) domain.EmbeddingUsage {
	if usage == nil {
		return domain.EmbeddingUsage{}
	}
	out := domain.EmbeddingUsage{PromptTokens: usage.PromptTokens, TotalTokens: usage.TotalTokens}
	if out.TotalTokens == 0 && out.PromptTokens > 0 {
		out.TotalTokens = out.PromptTokens
	}
	return out
}

// toBifrostMessages convertit les messages du domaine vers Bifrost. Partage par
// Chat et ChatStream pour que les deux chemins envoient exactement le meme
// payload au provider.
func toBifrostMessages(messages []domain.ChatMessage) []schemas.ChatMessage {
	out := make([]schemas.ChatMessage, 0, len(messages))
	for _, m := range messages {
		out = append(out, toBifrostMessage(m))
	}
	return out
}

// streamChunkError rend l'erreur d'un fragment, ou nil si le fragment porte du
// contenu. Bifrost transporte l'echec dans le meme canal que le contenu.
func streamChunkError(chunk *schemas.BifrostStreamChunk) error {
	if chunk == nil || chunk.BifrostError == nil {
		return nil
	}
	return formatBifrostError(chunk.BifrostError)
}

// streamChunkText extrait le texte incremental et le role d'un fragment.
func streamChunkText(chunk *schemas.BifrostStreamChunk) (delta, role string) {
	delta = streamChunkDelta(chunk)
	if choice := streamChoice(chunk); choice != nil && choice.Delta.Role != nil {
		role = *choice.Delta.Role
	}
	return delta, role
}

func streamChunkDelta(chunk *schemas.BifrostStreamChunk) string {
	choice := streamChoice(chunk)
	if choice == nil || choice.Delta.Content == nil {
		return ""
	}
	return *choice.Delta.Content
}

func streamChoice(chunk *schemas.BifrostStreamChunk) *schemas.ChatStreamResponseChoice {
	if chunk == nil || chunk.BifrostChatResponse == nil {
		return nil
	}
	choices := chunk.BifrostChatResponse.Choices
	if len(choices) == 0 || choices[0].ChatStreamResponseChoice == nil {
		return nil
	}
	choice := choices[0].ChatStreamResponseChoice
	if choice.Delta == nil {
		return nil
	}
	return choice
}

func chatParams(cfg *domain.ChatConfig) *schemas.ChatParameters {
	params := &schemas.ChatParameters{
		Temperature:         cfg.Temperature,
		TopP:                cfg.TopP,
		MaxCompletionTokens: cfg.MaxTokens,
		FrequencyPenalty:    cfg.FrequencyPenalty,
		PresencePenalty:     cfg.PresencePenalty,
		Tools:               toBifrostTools(cfg.Tools),
		ToolChoice:          toBifrostToolChoice(cfg.ToolChoice),
		ParallelToolCalls:   cfg.ParallelToolCalls,
	}
	if m := cfg.ResponseFormatMap(); m != nil {
		v := any(m)
		params.ResponseFormat = &v
	}
	// "none" desactive explicitement le thinking d'un modele qui raisonne par
	// defaut ; une valeur vide laisse le provider decider.
	if effort := strings.TrimSpace(cfg.EffectiveReasoningEffort()); effort != "" {
		params.Reasoning = &schemas.ChatReasoning{Effort: &effort}
	}
	if params.Temperature == nil &&
		params.TopP == nil &&
		params.MaxCompletionTokens == nil &&
		params.FrequencyPenalty == nil &&
		params.PresencePenalty == nil &&
		params.ResponseFormat == nil &&
		params.Reasoning == nil &&
		params.Tools == nil &&
		params.ToolChoice == nil &&
		params.ParallelToolCalls == nil {
		return nil
	}
	return params
}

func ExtractAssistantContent(resp *schemas.BifrostChatResponse) string {
	if resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	choice := resp.Choices[0]
	if choice.ChatNonStreamResponseChoice == nil || choice.ChatNonStreamResponseChoice.Message == nil {
		return ""
	}
	msg := choice.ChatNonStreamResponseChoice.Message
	if msg.Content != nil && msg.Content.ContentStr != nil {
		return *msg.Content.ContentStr
	}
	return ""
}
