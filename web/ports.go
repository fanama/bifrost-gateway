package web

import (
	"context"

	"bridge-gateway/application"
	"bridge-gateway/domain"
)

// Ports de l'UI : interfaces declarees cote consommateur (le serveur HTMX),
// avec le minimum d'operations utiles a chaque cas d'usage (ISP). Le serveur
// ne depend donc plus des types concrets des cas d'usage, mais d'abstractions
// qu'il declare lui-meme (DIP) : un stub de test remplace un cas d'usage sans
// instancier toute la chaine, et toute nouvelle methode ajoutee a un use case
// n'elargit pas automatiquement la surface du serveur.

// chatService envoie un message et rend la reponse enrichie.
type chatService interface {
	Send(ctx context.Context, cfgID string, history []domain.ChatMessage, message string, opts *domain.RequestOptions) (application.ChatResult, error)
}

// configService gere les configurations LLM depuis l'UI.
type configService interface {
	List(ctx context.Context) ([]domain.ChatConfig, error)
	ListByProject(ctx context.Context, projectID string) ([]domain.ChatConfig, error)
	Get(ctx context.Context, id string) (*domain.ChatConfig, error)
	Create(ctx context.Context, cfg *domain.ChatConfig) (*domain.ChatConfig, error)
	Update(ctx context.Context, id string, patch *domain.ChatConfig) (*domain.ChatConfig, error)
	Delete(ctx context.Context, id string) error
	SetActive(ctx context.Context, projectID string, id string) (*domain.ChatConfig, error)
}

// modelService rend les modeles connus, fusionnes catalogue + config + configs.
type modelService interface {
	List(ctx context.Context) ([]domain.ModelInfo, error)
	ListForProvider(ctx context.Context, provider string) ([]domain.ModelInfo, error)
}

// projectService gere les projets multi-tenant.
type projectService interface {
	List(ctx context.Context) ([]domain.Project, error)
	Get(ctx context.Context, id string) (*domain.Project, error)
	Create(ctx context.Context, name, description string) (*domain.Project, error)
}

// keyService gere les cles API de projet (secret affiche une seule fois).
type keyService interface {
	ListByProject(ctx context.Context, projectID string) ([]domain.APIKey, error)
	Get(ctx context.Context, id string) (*domain.APIKey, error)
	Create(ctx context.Context, projectID, name string) (*domain.APIKey, string, error)
	Delete(ctx context.Context, id string) error
}

// providerService gere les providers (nom, base URL, cle par defaut).
type providerService interface {
	List(ctx context.Context) ([]domain.Provider, error)
	Get(ctx context.Context, id string) (*domain.Provider, error)
	Create(ctx context.Context, name, baseURL, apiKey string) (*domain.Provider, error)
	Update(ctx context.Context, id, name, baseURL, apiKey string) (*domain.Provider, error)
	Delete(ctx context.Context, id string) error
}

// catalogService ajoute et retire des modeles du catalogue UI.
type catalogService interface {
	Create(ctx context.Context, name, provider, kind string) (*domain.CatalogModel, error)
	Delete(ctx context.Context, id string) error
}

// embeddingService execute un embedding pour le testeur.
type embeddingService interface {
	EmbedWithConfig(ctx context.Context, cfg *domain.ChatConfig, req *domain.EmbeddingRequest) (*domain.EmbeddingResponse, error)
}

// ragService expose l'ingestion, la recherche et les parametres RAG.
type ragService interface {
	Settings(ctx context.Context, projectID string) (*domain.RAGSettings, error)
	SaveSettings(ctx context.Context, settings *domain.RAGSettings) (*domain.RAGSettings, error)
	Ingest(ctx context.Context, projectID, fileName, contentType string, content []byte, opts application.RAGIngestOptions) (*domain.Document, error)
	IngestAsync(ctx context.Context, projectID, fileName, contentType string, content []byte, opts application.RAGIngestOptions) (*domain.IngestionTask, error)
	Task(ctx context.Context, projectID, taskID string) (*domain.IngestionTask, error)
	RetryTask(ctx context.Context, projectID, taskID string) (*domain.IngestionTask, error)
	Documents(ctx context.Context, projectID string) ([]domain.Document, error)
	DocumentChunks(ctx context.Context, projectID, documentID string) (*domain.Document, []domain.Chunk, error)
	DeleteDocument(ctx context.Context, projectID, documentID string) error
	Query(ctx context.Context, projectID, question string, opts application.RAGQueryOptions) (*domain.Answer, error)
	Search(ctx context.Context, projectID, question string, opts application.RAGQueryOptions) (*domain.RAGSearchResult, error)
	IndexStatus(ctx context.Context, projectID string) (domain.RAGIndexStatus, error)
	RebuildIndex(ctx context.Context, projectID string) (domain.RAGIndexStatus, error)
}

// metricsService rend un instantane des compteurs de supervision et le journal
// des appels LLM. Le serveur UI ne depend pas du collecteur concret : un stub
// suffit aux tests, et un autre backend (Prometheus, OTel) remplacerait
// l'adaptateur sans changer la page.
type metricsService interface {
	Snapshot() domain.MetricsSnapshot
	// Logs rend les derniers appels LLM, le plus recent d'abord.
	Logs() []domain.CallLog
	// Subscribe ouvre le flux pub/sub des instantanes pour le tableau de
	// bord SSE. La fonction rendue libere l'abonnement.
	Subscribe() (<-chan domain.MetricsSnapshot, func())
}
