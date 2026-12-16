package chat

import (
	"net/http"
	"strings"
	"time"

	"bridge-gateway/domain"
	"bridge-gateway/handlers/httpx"
)

func (h *ChatHandler) handleMasterStream(w http.ResponseWriter, r *http.Request, req *domain.ChatRequest) {
	if !httpx.ValidMessages(w, req) {
		return
	}

	enriched, err := h.enrichment.Enrich(req)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}

	content := ""
	if len(enriched.Messages) > 0 {
		content = "Enriched request processed. Model: " + req.Model
	}

	stream, _ := domain.StreamViaFallback(domain.LLMResult{
		Content: content,
		Model:   req.Model,
	}, nil)
	writeSSE(w, r, stream, req.Model, req.StreamOptions)
}

func (h *ChatHandler) handleProjectStream(w http.ResponseWriter, r *http.Request, req *domain.ChatRequest, projectID string) {
	cfg, err := h.configs.Active(r.Context(), projectID)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	if !httpx.ValidMessages(w, req) {
		return
	}

	// La conversation part entiere : les appels d'outil et leurs resultats sont
	// ce qui permet a l'agent de boucler sans que le bridge les perde.
	stream, err := h.chat.StreamMessages(r.Context(), cfg.ID, req.Messages, domain.OptionsFrom(req))
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}

	writeSSE(w, r, stream, cfg.Model, req.StreamOptions)
}

// writeSSE emits the OpenAI SSE chunk sequence: assistant role chunk, content
// delta chunks, finish_reason chunk, optional usage chunk, and [DONE].
func writeSSE(w http.ResponseWriter, r *http.Request, stream <-chan domain.StreamEvent, model string, opts *domain.StreamOptions) {
	sse, ok := newSSEWriter(w)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "streaming is not supported by this server")
		return
	}

	base := ChatCompletionChunk{
		ID:      newCompletionID(),
		Object:  "chat.completion.chunk",
		Created: time.Now().Unix(),
	}
	sse.writeFrame(withChunk(base, model, ChunkDelta{Role: "assistant"}))

	pumpSSEStream(r, sse, base, stream, model, opts)
}

func pumpSSEStream(r *http.Request, sse *sseWriter, base ChatCompletionChunk, stream <-chan domain.StreamEvent, model string, opts *domain.StreamOptions) {
	var assembly streamAssembly
	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-stream:
			if !open {
				finishStream(sse, base, model, &assembly, opts)
				return
			}
			if handleSSEEvent(sse, base, event, &model, &assembly, opts) {
				return
			}
		}
	}
}

func handleSSEEvent(sse *sseWriter, base ChatCompletionChunk, event domain.StreamEvent, model *string, assembly *streamAssembly, opts *domain.StreamOptions) bool {
	if event.Err != nil {
		sse.writeFrame(map[string]any{"error": map[string]any{
			"message": event.Err.Error(),
			"type":    httpx.ErrTypeServer,
			"param":   nil,
			"code":    nil,
		}})
		sse.writeDone()
		return true
	}
	if event.Model != "" {
		*model = event.Model
	}
	if event.Delta != "" {
		assembly.content.WriteString(event.Delta)
		sse.writeFrame(withChunk(base, *model, ChunkDelta{Content: event.Delta}))
	}
	if len(event.ToolCalls) > 0 {
		assembly.hasToolCalls = true
		sse.writeFrame(withChunk(base, *model, ChunkDelta{ToolCalls: chunkToolCalls(event.ToolCalls)}))
	}
	if event.Done {
		finishStream(sse, base, *model, assembly, opts)
		return true
	}
	return false
}

// chunkToolCalls traduit les fragments du domaine vers la forme OpenAI. Le type
// "function" est le seul utilise, mais un provider peut l'omettre : on le
// retablit pour que le client n'ait pas a le deduire.
func chunkToolCalls(deltas []domain.ToolCallDelta) []ChunkToolCall {
	out := make([]ChunkToolCall, 0, len(deltas))
	for _, delta := range deltas {
		callType := delta.Type
		if callType == "" {
			callType = "function"
		}
		out = append(out, ChunkToolCall{
			Index:    delta.Index,
			ID:       delta.ID,
			Type:     callType,
			Function: ChunkToolFunction{Name: delta.Name, Arguments: delta.Arguments},
		})
	}
	return out
}

// streamAssembly collecte de quoi fermer le flux : le texte assemble pour les
// tokens estimes et la presence d'appels d'outil pour le finish_reason.
type streamAssembly struct {
	content      strings.Builder
	hasToolCalls bool
}

func (a *streamAssembly) finishReason() string {
	if a.hasToolCalls {
		return "tool_calls"
	}
	return "stop"
}

func finishStream(sse *sseWriter, base ChatCompletionChunk, model string, assembly *streamAssembly, opts *domain.StreamOptions) {
	sse.writeFrame(withChunkFinish(base, model, assembly.finishReason()))

	if opts != nil && opts.IncludeUsage {
		usage := buildUsage(assembly.content.String())
		final := base
		final.Model = model
		final.Choices = []ChunkChoice{}
		final.Usage = &usage
		sse.writeFrame(final)
	}

	sse.writeDone()
}

func buildUsage(content string) Usage {
	promptTokens, completionTokens := estimateTokens(content)
	return Usage{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
	}
}
