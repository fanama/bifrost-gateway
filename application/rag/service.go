// Package rag orchestrates document ingestion and grounded answers. It depends
// only on domain ports: persistence, extraction, embeddings and chat are
// injected by the composition root.
package rag

import (
	"strings"
	"sync"
	"time"

	"bridge-gateway/domain"
	domainrag "bridge-gateway/domain/rag"
)

// ingestWorkers bounds how many asynchronous ingestions run at the same time.
const ingestWorkers = 4

// IngestOptions tunes one ingestion call. Zero values fall back to the domain
// defaults.
type IngestOptions struct {
	EmbeddingModel string
	ChunkSize      int
	ChunkOverlap   int
	ChunkingMethod string
}

// QueryOptions tunes retrieval and generation for one question.
type QueryOptions struct {
	EmbeddingModel string
	TopK           int
	SystemPrompt   string
	// ScoreThreshold drops passages whose final score is below it when positive.
	ScoreThreshold float64
}

// Service is the RAG application service. ids and now are injectable so tests
// can assert deterministic entities without touching the clock.
type Service struct {
	docs      domainrag.DocumentRepository
	chunks    domainrag.ChunkRepository
	extractor domainrag.TextExtractor
	embedder  domain.EmbeddingProvider
	configs   domain.ChatConfigRepository
	settings  domainrag.SettingsRepository
	llm       domain.LLMProvider
	index     domainrag.ChunkIndex
	tasks     domainrag.TaskRepository
	broker    domainrag.TaskBroker
	ids       func() string
	now       func() time.Time

	mu      sync.Mutex
	jobs    map[string]*taskJob
	workers chan struct{}
}

// NewService wires the use case with its outbound ports.
func NewService(
	docs domainrag.DocumentRepository,
	chunks domainrag.ChunkRepository,
	extractor domainrag.TextExtractor,
	embedder domain.EmbeddingProvider,
	configs domain.ChatConfigRepository,
	settings domainrag.SettingsRepository,
	llm domain.LLMProvider,
) *Service {
	return &Service{
		docs:      docs,
		chunks:    chunks,
		extractor: extractor,
		embedder:  embedder,
		configs:   configs,
		settings:  settings,
		llm:       llm,
		ids:       domain.NewID,
		now:       time.Now,
		jobs:      map[string]*taskJob{},
		workers:   make(chan struct{}, ingestWorkers),
	}
}

// WithIndex attaches the optional vector index. A nil index keeps the historical
// exact-scan behaviour, which is what tests and degraded deployments use.
func (s *Service) WithIndex(index domainrag.ChunkIndex) *Service {
	s.index = index
	return s
}

// WithTasks attaches the asynchronous ingestion task store and its SSE broker.
func (s *Service) WithTasks(tasks domainrag.TaskRepository, broker domainrag.TaskBroker) *Service {
	s.tasks = tasks
	s.broker = broker
	return s
}

func trimProject(projectID string) string {
	return strings.TrimSpace(projectID)
}
