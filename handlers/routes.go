package handlers

import "net/http"

// RegisterRoutes registers the OpenAI-compatible /v1 API surface on mux.
// Keeping this isolated from main() ensures contract tests exercise the exact
// same route registrations as production.
func RegisterRoutes(mux *http.ServeMux, chat *ChatHandler, models *ModelsHandler, embeddings *EmbeddingHandler) {
	mux.HandleFunc("/v1/chat/completions", chat.HandleChatCompletion)

	if embeddings != nil {
		mux.HandleFunc("/v1/embeddings", embeddings.HandleEmbedding)
	}

	mux.HandleFunc("/v1/models", models.HandleList)
	mux.HandleFunc("/v1/models/{model}", models.HandleRetrieve)

	// Fallback for unknown /v1/ routes: return an OpenAI JSON error envelope
	// instead of net/http's plain-text 404.
	mux.HandleFunc("/v1/", models.HandleNotFound)
}

// RegisterRAGRoutes registers the retrieval-augmented generation surface. It
// is separate from RegisterRoutes so existing callers keep their contract.
func RegisterRAGRoutes(mux *http.ServeMux, rag *RAGHandler) {
	if rag == nil {
		return
	}
	mux.HandleFunc("/v1/rag/documents", rag.HandleDocuments)
	mux.HandleFunc("/v1/rag/documents/", rag.HandleDocumentByID)
	mux.HandleFunc("/v1/rag/query", rag.HandleQuery)
	mux.HandleFunc("/v1/rag/search", rag.HandleSearch)
	mux.HandleFunc("/v1/rag/index/status", rag.HandleIndexStatus)
	mux.HandleFunc("/v1/rag/index/rebuild", rag.HandleIndexRebuild)
	mux.HandleFunc("/v1/rag/tasks", rag.HandleTasks)
	mux.HandleFunc("/v1/rag/tasks/stream", rag.HandleTaskStream)
	mux.HandleFunc("/v1/rag/tasks/", rag.HandleTaskByID)
}
