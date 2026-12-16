package rag

import (
	"context"
	"path"
	"strconv"
	"strings"

	"bridge-gateway/domain"
	domainrag "bridge-gateway/domain/rag"
)

// ingestState holds the artifacts of a staged ingestion so a failed async task
// can resume from the stage it reached instead of replaying the pipeline.
type ingestState struct {
	settings    *domainrag.Settings
	opts        IngestOptions
	initialized bool
	text        string
	textDone    bool
	passages    []domainrag.Passage
	chunkDone   bool
	vectors     [][]float32
	model       string
	embedDone   bool
	doc         *domainrag.Document
	chunks      []domainrag.Chunk
	persisted   bool
}

// Ingest validates, extracts, chunks, embeds and persists one document. The
// document row is written before its chunks so a failed chunk write is rolled
// back by deleting the row.
func (s *Service) Ingest(
	ctx context.Context,
	projectID, fileName, contentType string,
	content []byte,
	opts IngestOptions,
) (*domainrag.Document, error) {
	return s.ingestRun(ctx, projectID, fileName, contentType, content, opts, &ingestState{}, nil)
}

// ingestRun runs the pipeline stages, reusing every artifact already present in
// state and reporting each stage to observer (nil for synchronous ingestion).
func (s *Service) ingestRun(
	ctx context.Context,
	projectID, fileName, contentType string,
	content []byte,
	opts IngestOptions,
	state *ingestState,
	observer func(string),
) (*domainrag.Document, error) {
	projectID, fileName, err := validateUpload(projectID, fileName, content)
	if err != nil {
		return nil, err
	}
	if err := s.prepareIngest(ctx, projectID, opts, state); err != nil {
		return nil, err
	}
	if err := s.extractStage(ctx, projectID, fileName, content, state, observer); err != nil {
		return nil, err
	}
	if err := s.chunkStage(ctx, projectID, state, observer); err != nil {
		return nil, err
	}
	if err := s.embedStage(ctx, projectID, state, observer); err != nil {
		return nil, err
	}
	if err := s.persistStage(ctx, projectID, fileName, contentType, len(content), state, observer); err != nil {
		return nil, err
	}
	return state.doc, nil
}

func (s *Service) prepareIngest(ctx context.Context, projectID string, opts IngestOptions, state *ingestState) error {
	if state.initialized {
		return nil
	}
	settings, err := s.resolvedSettings(ctx, projectID)
	if err != nil {
		return err
	}
	state.settings = settings
	state.opts = applyIngestSettings(settings, opts)
	state.initialized = true
	return nil
}

func (s *Service) extractStage(
	ctx context.Context,
	projectID, fileName string,
	content []byte,
	state *ingestState,
	observer func(string),
) error {
	if state.textDone {
		return nil
	}
	reportStage(observer, domainrag.StageExtract)
	text, err := s.extractor.Extract(ctx, projectID, fileName, content)
	if err != nil {
		return err
	}
	state.text, state.textDone = text, true
	return nil
}

func (s *Service) chunkStage(
	ctx context.Context,
	projectID string,
	state *ingestState,
	observer func(string),
) error {
	if state.chunkDone {
		return nil
	}
	reportStage(observer, domainrag.StageChunk)
	passages, err := s.chunkPassages(ctx, projectID, state.text, state.opts)
	if err != nil {
		return err
	}
	state.passages, state.chunkDone = passages, true
	return nil
}

func (s *Service) embedStage(
	ctx context.Context,
	projectID string,
	state *ingestState,
	observer func(string),
) error {
	if state.embedDone {
		return nil
	}
	reportStage(observer, domainrag.StageEmbed)
	vectors, model, err := s.embedPassages(ctx, projectID, state)
	if err != nil {
		return err
	}
	state.vectors, state.model, state.embedDone = vectors, model, true
	return nil
}

func (s *Service) embedPassages(ctx context.Context, projectID string, state *ingestState) ([][]float32, string, error) {
	texts := make([]string, len(state.passages))
	for i, passage := range state.passages {
		texts[i] = passage.Text
	}
	vectors, model, err := s.embedTexts(ctx, projectID, texts, state.opts.EmbeddingModel)
	if err != nil {
		return nil, "", err
	}
	if domainrag.NormalizeChunkingMethod(state.opts.ChunkingMethod) == domainrag.ChunkingLate {
		return s.applyLateChunking(ctx, projectID, state.text, vectors, state.opts.EmbeddingModel, model)
	}
	return vectors, model, nil
}

// applyLateChunking blends the whole-document vector into every passage vector
// so a passage carrying a pronoun keeps a trace of the document's meaning.
func (s *Service) applyLateChunking(
	ctx context.Context,
	projectID, text string,
	vectors [][]float32,
	embedModel, model string,
) ([][]float32, string, error) {
	contextVectors, _, err := s.embedTexts(ctx, projectID, []string{domainrag.DocumentContext(text)}, embedModel)
	if err != nil {
		return nil, "", err
	}
	if len(contextVectors) != 1 {
		return nil, "", &domain.InvalidRequestError{Param: "embedding", Reason: "embedding provider returned no document vector"}
	}
	for i := range vectors {
		vectors[i] = domainrag.BlendVector(contextVectors[0], vectors[i], domainrag.LateContextWeight)
	}
	return vectors, model, nil
}

func (s *Service) persistStage(
	ctx context.Context,
	projectID, fileName, contentType string,
	size int,
	state *ingestState,
	observer func(string),
) error {
	if state.doc == nil {
		doc := newDocument(s, projectID, fileName, contentType, size, len(state.passages), state.model)
		if err := doc.Validate(); err != nil {
			return err
		}
		state.doc = doc
		state.chunks = buildChunks(s, doc, state.passages, state.vectors)
	}
	reportStage(observer, domainrag.StageIndex)
	if !state.persisted {
		if err := s.persist(ctx, state.doc, state.chunks); err != nil {
			return err
		}
		state.persisted = true
	}
	s.indexChunks(ctx, state.doc.ProjectID, state.doc.EmbeddingModel, state.chunks, state.settings)
	return nil
}

func reportStage(observer func(string), stage string) {
	if observer != nil {
		observer(stage)
	}
}

func validateUpload(projectID, fileName string, content []byte) (string, string, error) {
	projectID = trimProject(projectID)
	fileName = path.Base(strings.TrimSpace(fileName))
	if projectID == "" {
		return "", "", &domain.ValidationError{Fields: []string{"project_id"}}
	}
	if fileName == "" || fileName == "." || fileName == "/" {
		return "", "", &domain.ValidationError{Fields: []string{"file_name"}}
	}
	if len(content) == 0 {
		return "", "", &domain.InvalidRequestError{Param: "file", Reason: "file is empty"}
	}
	return projectID, fileName, nil
}

func newDocument(s *Service, projectID, fileName, contentType string, size, chunks int, model string) *domainrag.Document {
	return &domainrag.Document{
		ID:             s.ids(),
		ProjectID:      projectID,
		FileName:       fileName,
		ContentType:    strings.TrimSpace(contentType),
		SizeBytes:      size,
		ChunkCount:     chunks,
		EmbeddingModel: model,
		CreatedAt:      s.now().UTC(),
	}
}

func buildChunks(s *Service, doc *domainrag.Document, passages []domainrag.Passage, vectors [][]float32) []domainrag.Chunk {
	chunks := make([]domainrag.Chunk, len(passages))
	for i, passage := range passages {
		chunks[i] = domainrag.Chunk{
			ID:             doc.ID + ":" + strconv.Itoa(i),
			DocumentID:     doc.ID,
			ProjectID:      doc.ProjectID,
			FileName:       doc.FileName,
			Ordinal:        i,
			Text:           passage.Text,
			ParentText:     passage.ParentText,
			Graph:          passage.Graph,
			EmbeddingModel: doc.EmbeddingModel,
			Vector:         vectors[i],
			CreatedAt:      doc.CreatedAt,
		}
	}
	return chunks
}

func (s *Service) persist(ctx context.Context, doc *domainrag.Document, chunks []domainrag.Chunk) error {
	if err := s.docs.Create(ctx, doc); err != nil {
		return err
	}
	if err := s.chunks.ReplaceForDocument(ctx, doc.ProjectID, doc.ID, chunks); err != nil {
		_ = s.docs.Delete(ctx, doc.ID)
		return err
	}
	return nil
}

// Documents lists the indexed documents of a project, newest first.
func (s *Service) Documents(ctx context.Context, projectID string) ([]domainrag.Document, error) {
	projectID = trimProject(projectID)
	if projectID == "" {
		return nil, &domain.ValidationError{Fields: []string{"project_id"}}
	}
	return s.docs.ListByProject(ctx, projectID)
}

// DeleteDocument removes a document and every passage derived from it.
func (s *Service) DeleteDocument(ctx context.Context, projectID, documentID string) error {
	projectID = trimProject(projectID)
	documentID = strings.TrimSpace(documentID)
	doc, err := s.docs.Get(ctx, documentID)
	if err != nil {
		return err
	}
	if doc.ProjectID != projectID {
		return domainrag.ErrDocumentNotFound
	}
	if err := s.chunks.DeleteByDocument(ctx, projectID, documentID); err != nil {
		return err
	}
	if err := s.docs.Delete(ctx, documentID); err != nil {
		return err
	}
	s.removeIndexedDocument(ctx, projectID, documentID)
	return nil
}
