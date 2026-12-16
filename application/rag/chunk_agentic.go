package rag

import (
	"context"

	"bridge-gateway/domain"
	"bridge-gateway/domain/errs"
	domainrag "bridge-gateway/domain/rag"
)

// agenticPassages asks the project's active chat model to split each document
// window into coherent passages. A document longer than AgenticMaxChars is
// split into paragraph-aligned windows first.
func (s *Service) agenticPassages(ctx context.Context, projectID, text string, opts IngestOptions) ([]domainrag.Passage, error) {
	cfg, err := s.activeConfig(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if s.llm == nil {
		return nil, errs.New(errs.CodeInternal, "agentic chunking needs a chat model")
	}
	size := opts.ChunkSize
	if size <= 0 {
		size = domainrag.DefaultChunkSize
	}
	var passages []domainrag.Passage
	for _, window := range domainrag.AgenticWindows(text, domainrag.AgenticMaxChars) {
		pieces, err := s.agenticWindow(ctx, cfg, window, size)
		if err != nil {
			return nil, err
		}
		for _, piece := range pieces {
			passages = append(passages, domainrag.Passage{Text: piece})
		}
	}
	return passages, nil
}

func (s *Service) agenticWindow(ctx context.Context, cfg *domain.ChatConfig, window string, size int) ([]string, error) {
	system, user := domainrag.AgenticPrompt(window, size)
	reply, err := s.llm.Chat(ctx, cfg, []domain.ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	})
	if err != nil {
		return nil, err
	}
	return domainrag.ParseAgenticChunks(reply.Content)
}
