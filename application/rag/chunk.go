package rag

import (
	"context"

	"bridge-gateway/domain"
	domainrag "bridge-gateway/domain/rag"
)

// chunkPassages applies the project's chunking method to extracted text and
// rejects a document that yields no passage. Methods that need embeddings or
// the chat model are orchestrated here while pure text strategies stay in the
// domain.
func (s *Service) chunkPassages(ctx context.Context, projectID, text string, opts IngestOptions) ([]domainrag.Passage, error) {
	passages, err := s.strategyPassages(ctx, projectID, text, opts)
	if err != nil {
		return nil, err
	}
	if len(passages) == 0 {
		return nil, &domain.InvalidRequestError{Param: "file", Reason: "document has no readable text"}
	}
	return passages, nil
}

func (s *Service) strategyPassages(ctx context.Context, projectID, text string, opts IngestOptions) ([]domainrag.Passage, error) {
	size, overlap := opts.ChunkSize, opts.ChunkOverlap
	switch domainrag.NormalizeChunkingMethod(opts.ChunkingMethod) {
	case domainrag.ChunkingSemantic:
		return s.semanticPassages(ctx, projectID, text, opts)
	case domainrag.ChunkingRecursive:
		return domainrag.TextPassages(domainrag.SplitText(text, size, overlap)), nil
	case domainrag.ChunkingStructural:
		return domainrag.TextPassages(domainrag.ChunkStructural(text, size, overlap)), nil
	case domainrag.ChunkingParentChild:
		return domainrag.ChunkParentChild(text, size, overlap), nil
	case domainrag.ChunkingGraph:
		return domainrag.ChunkGraph(text, size, overlap), nil
	case domainrag.ChunkingAgentic:
		return s.agenticPassages(ctx, projectID, text, opts)
	case domainrag.ChunkingSentence:
		return domainrag.TextPassages(domainrag.ChunkSentences(text, size, overlap)), nil
	case domainrag.ChunkingMarkdown:
		return domainrag.TextPassages(domainrag.ChunkMarkdown(text, size, overlap)), nil
	default:
		return domainrag.TextPassages(domainrag.ChunkText(text, size, overlap)), nil
	}
}

// semanticPassages embeds each sentence once, then groups the neighbours whose
// vectors are close. The extra batch is paid at ingestion only; the resulting
// passages are embedded again with the document, like every other method.
func (s *Service) semanticPassages(ctx context.Context, projectID, text string, opts IngestOptions) ([]domainrag.Passage, error) {
	units := domainrag.SplitSentences(text)
	if len(units) == 0 {
		return nil, nil
	}
	vectors, _, err := s.embedTexts(ctx, projectID, units, opts.EmbeddingModel)
	if err != nil {
		return nil, err
	}
	return domainrag.TextPassages(domainrag.GroupSemantic(units, vectors, opts.ChunkSize)), nil
}
