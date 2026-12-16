package web

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"bridge-gateway/application"
	"bridge-gateway/domain"
)

type stubProjects struct{}

func (stubProjects) List(context.Context) ([]domain.Project, error) {
	return []domain.Project{{ID: "p1", Name: "Projet RAG"}}, nil
}
func (stubProjects) Get(context.Context, string) (*domain.Project, error) {
	return &domain.Project{ID: "p1", Name: "Projet RAG"}, nil
}
func (stubProjects) Create(context.Context, string, string) (*domain.Project, error) {
	return &domain.Project{ID: "p1", Name: "Projet RAG"}, nil
}

type stubModels struct{}

func (stubModels) List(context.Context) ([]domain.ModelInfo, error) { return nil, nil }
func (stubModels) ListForProvider(context.Context, string) ([]domain.ModelInfo, error) {
	return nil, nil
}

type stubRAG struct {
	saved    *domain.RAGSettings
	queries  []application.RAGQueryOptions
	noConfig bool
	task     *domain.IngestionTask
}

func (s *stubRAG) Settings(context.Context, string) (*domain.RAGSettings, error) {
	settings := domain.RAGSettings{
		ProjectID: "p1", EmbeddingModel: domain.ModelLocalEmbedding, TopK: 4,
		ChunkSize: 1000, ChunkOverlap: 200, ChunkingMethod: domain.RAGChunkingFixed,
		RetrievalMode: domain.RAGRetrievalDense, RetrievalCandidates: 4,
		Reranker: domain.RAGRerankNone, MMRLambda: 0.7,
	}
	return &settings, nil
}
func (s *stubRAG) SaveSettings(_ context.Context, settings *domain.RAGSettings) (*domain.RAGSettings, error) {
	copy := *settings
	s.saved = &copy
	return &copy, nil
}
func (s *stubRAG) Ingest(context.Context, string, string, string, []byte, application.RAGIngestOptions) (*domain.Document, error) {
	return &domain.Document{ID: "d1", FileName: "notes.txt", ChunkCount: 1}, nil
}
func (s *stubRAG) IngestAsync(_ context.Context, _ string, fileName, _ string, _ []byte, _ application.RAGIngestOptions) (*domain.IngestionTask, error) {
	task := domain.IngestionTask{TaskID: "t1", ProjectID: "p1", FileName: fileName, Status: domain.RAGTaskSucceeded, Stage: "index", ChunksIndexed: 1, DocumentID: "d1"}
	if s.task != nil {
		task = *s.task
	}
	return &task, nil
}
func (s *stubRAG) Task(context.Context, string, string) (*domain.IngestionTask, error) {
	task := domain.IngestionTask{TaskID: "t1", ProjectID: "p1", FileName: "notes.txt", Status: domain.RAGTaskSucceeded, Stage: "index", ChunksIndexed: 1, DocumentID: "d1"}
	if s.task != nil {
		task = *s.task
	}
	return &task, nil
}
func (s *stubRAG) RetryTask(context.Context, string, string) (*domain.IngestionTask, error) {
	task := domain.IngestionTask{TaskID: "t1", ProjectID: "p1", FileName: "notes.txt", Status: domain.RAGTaskQueued, Stage: "embed"}
	if s.task != nil {
		task = *s.task
		task.Status = domain.RAGTaskQueued
		task.Stage = "embed"
		task.Retryable = false
	}
	return &task, nil
}
func (s *stubRAG) Documents(context.Context, string) ([]domain.Document, error) {
	return []domain.Document{{ID: "d1", FileName: "notes.txt", ChunkCount: 1, EmbeddingModel: domain.ModelLocalEmbedding}}, nil
}
func (s *stubRAG) DocumentChunks(context.Context, string, string) (*domain.Document, []domain.Chunk, error) {
	return &domain.Document{ID: "d1", FileName: "notes.txt", ChunkCount: 1, EmbeddingModel: domain.ModelLocalEmbedding},
		[]domain.Chunk{{ID: "d1:0", DocumentID: "d1", FileName: "notes.txt", Ordinal: 0, Text: "Passage alpha complet"}}, nil
}
func (s *stubRAG) DeleteDocument(context.Context, string, string) error { return nil }
func (s *stubRAG) Query(context.Context, string, string, application.RAGQueryOptions) (*domain.Answer, error) {
	if s.noConfig {
		return nil, domain.ErrNoActiveConfig
	}
	return &domain.Answer{Answer: "Orion [1]", HasContext: true, Model: "test"}, nil
}
func (s *stubRAG) Search(_ context.Context, _ string, _ string, opts application.RAGQueryOptions) (*domain.RAGSearchResult, error) {
	s.queries = append(s.queries, opts)
	return &domain.RAGSearchResult{
		Chunks: []domain.RetrievedChunk{{
			Chunk: domain.Chunk{FileName: "notes.txt", Ordinal: 0, Text: "Passage alpha"},
			Score: 0.9,
		}},
		IndexState: domain.RAGIndexReady,
	}, nil
}

func (s *stubRAG) IndexStatus(context.Context, string) (domain.RAGIndexStatus, error) {
	return domain.RAGIndexStatus{ProjectID: "p1", State: domain.RAGIndexReady, Nodes: 4}, nil
}

func (s *stubRAG) RebuildIndex(context.Context, string) (domain.RAGIndexStatus, error) {
	return domain.RAGIndexStatus{ProjectID: "p1", State: domain.RAGIndexBuilding}, nil
}

func newRAGWebServer(t *testing.T, rag *stubRAG) *http.ServeMux {
	t.Helper()
	server, err := NewServer(nil, nil, stubModels{}, stubProjects{}, nil, nil, nil, nil, nil, "", rag)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	mux := http.NewServeMux()
	server.Register(mux)
	return mux
}

func TestRAGPageRendersSettingsAndCorpus(t *testing.T) {
	rag := &stubRAG{}
	mux := newRAGWebServer(t, rag)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rag", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Corpus et test") {
		t.Fatalf("rag page: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "notes.txt") {
		t.Fatalf("documents missing from merged page: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `id="rag-document-dialog"`) {
		t.Fatalf("document dialog missing: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `name="chunking_method"`) {
		t.Fatalf("chunking method selector missing: %s", rec.Body.String())
	}
	for _, want := range []string{`aria-labelledby="rag-settings-svg-title`, "Paramétrage RAG", "Index HNSW", "local-embedding", "1000 car. · chev. 200", "top_k 4 passages", `id="rag-svg-chunk-method"`, `id="rag-svg-topk"`, "window.ragSvgSync", `data-field="chunking_method"`, `data-field="embedding_model"`, `data-field="hnsw_m"`, `data-edit="chunk"`, `data-edit="hnsw"`, `id="rag-edit-dialog"`, "window.ragOpenModal", "window.ragSaveModal", `class="rag-details"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("settings diagram missing %q: %s", want, rec.Body.String())
		}
	}
	for _, method := range []string{"fixed", "sentence", "markdown", "semantic"} {
		if !strings.Contains(rec.Body.String(), `value="`+method+`"`) {
			t.Fatalf("chunking method %q not offered: %s", method, rec.Body.String())
		}
	}
	for _, name := range []string{"retrieval_mode", "retrieval_candidates", "reranker", "mmr_lambda"} {
		if !strings.Contains(rec.Body.String(), `name="`+name+`"`) {
			t.Fatalf("pipeline field %q missing: %s", name, rec.Body.String())
		}
	}
	for _, mode := range []string{"dense", "hybrid"} {
		if !strings.Contains(rec.Body.String(), `value="`+mode+`"`) {
			t.Fatalf("retrieval mode %q not offered: %s", mode, rec.Body.String())
		}
	}

	form := url.Values{
		"project_id": {"p1"}, "embedding_model": {domain.ModelLocalEmbedding},
		"top_k": {"3"}, "chunk_size": {"800"}, "chunk_overlap": {"100"},
		"chunking_method": {"sentence"},
		"retrieval_mode":  {"hybrid"}, "retrieval_candidates": {"6"},
		"reranker": {"mmr"}, "mmr_lambda": {"0.5"},
		"hnsw_m": {"16"}, "hnsw_ef_construction": {"200"}, "hnsw_ef_search": {"64"},
		"hnsw_tombstone_rebuild_ratio": {"0.2"}, "hnsw_memory_limit_mb": {"64"},
		"hnsw_recall_sample_rate": {"0"},
	}
	req := httptest.NewRequest(http.MethodPost, "/rag/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rag.saved == nil || rag.saved.TopK != 3 {
		t.Fatalf("settings save: code=%d saved=%#v body=%s", rec.Code, rag.saved, rec.Body.String())
	}
	if rag.saved.HNSWM != 16 {
		t.Fatalf("hnsw_m not parsed: %#v", rag.saved)
	}
	if rag.saved.ChunkingMethod != "sentence" {
		t.Fatalf("chunking_method not parsed: %#v", rag.saved)
	}
	if rag.saved.RetrievalMode != "hybrid" || rag.saved.RetrievalCandidates != 6 {
		t.Fatalf("retrieval fields not parsed: %#v", rag.saved)
	}
	if rag.saved.Reranker != "mmr" || rag.saved.MMRLambda != 0.5 {
		t.Fatalf("rerank fields not parsed: %#v", rag.saved)
	}
}

func TestRAGAnswerFallsBackToSearchWithoutActiveConfig(t *testing.T) {
	mux := newRAGWebServer(t, &stubRAG{noConfig: true})

	form := url.Values{"project_id": {"p1"}, "question": {"alpha ?"}, "mode": {"answer"}}
	req := httptest.NewRequest(http.MethodPost, "/rag/query", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback: code=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Aucune configuration active") || !strings.Contains(body, "Passage alpha") {
		t.Fatalf("fallback body: %s", body)
	}
}

func TestRAGUploadFragmentKeepsProjectScope(t *testing.T) {
	mux := newRAGWebServer(t, &stubRAG{})
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("file", "notes.txt")
	_, _ = part.Write([]byte("bonjour"))
	_ = writer.WriteField("project_id", "p1")
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/rag/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	out := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(out, "notes.txt") {
		t.Fatalf("upload fragment: code=%d body=%s", rec.Code, out)
	}
	if !strings.Contains(out, "/rag/documents/d1/chunks?project_id=p1") {
		t.Fatalf("chunk link lost the project: %s", out)
	}
	if !strings.Contains(out, `name="project_id" value="p1"`) {
		t.Fatalf("delete form lost the project: %s", out)
	}
}

func TestRAGUploadShowsStepSVGAndRetryOnFailure(t *testing.T) {
	task := &domain.IngestionTask{TaskID: "t1", ProjectID: "p1", FileName: "notes.txt", Status: domain.RAGTaskFailed, Stage: "embed", Error: "provider down", Retryable: true}
	mux := newRAGWebServer(t, &stubRAG{task: task})

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("file", "notes.txt")
	_, _ = part.Write([]byte("bonjour"))
	_ = writer.WriteField("project_id", "p1")
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/rag/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	out := rec.Body.String()
	for _, want := range []string{"Étapes de l'import", "ragu-failed", "provider down", "/rag/upload/retry?project_id=p1", "Réessayer"} {
		if !strings.Contains(out, want) {
			t.Fatalf("failed upload missing %q: %s", want, out)
		}
	}

	retry := httptest.NewRequest(http.MethodPost, "/rag/upload/retry?project_id=p1&task_id=t1", nil)
	retryRec := httptest.NewRecorder()
	mux.ServeHTTP(retryRec, retry)
	retried := retryRec.Body.String()
	if !strings.Contains(retried, "ragu-active") || !strings.Contains(retried, "/rag/upload/status?project_id=p1") {
		t.Fatalf("retry did not resume polling: %s", retried)
	}
}

func TestRAGLegacyPagesRedirect(t *testing.T) {
	mux := newRAGWebServer(t, &stubRAG{})
	for _, path := range []string{"/rag/settings", "/rag/test"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?project_id=p1", nil))
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/rag?project_id=p1" {
			t.Fatalf("%s redirect: code=%d location=%q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestRAGDocumentChunksFragment(t *testing.T) {
	mux := newRAGWebServer(t, &stubRAG{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rag/documents/d1/chunks?project_id=p1", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Passage alpha complet") {
		t.Fatalf("chunks fragment: code=%d body=%s", rec.Code, body)
	}
	if !strings.Contains(body, "passage #0") || !strings.Contains(body, "notes.txt") {
		t.Fatalf("chunk metadata missing: %s", body)
	}
}

func TestRAGPageSearches(t *testing.T) {
	rag := &stubRAG{}
	mux := newRAGWebServer(t, rag)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rag", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "notes.txt") {
		t.Fatalf("rag page: code=%d body=%s", rec.Code, rec.Body.String())
	}

	form := url.Values{"project_id": {"p1"}, "question": {"alpha ?"}, "mode": {"search"}, "top_k": {"2"}}
	req := httptest.NewRequest(http.MethodPost, "/rag/query", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Passage alpha") {
		t.Fatalf("search: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(rag.queries) != 1 || rag.queries[0].TopK != 2 {
		t.Fatalf("top_k not forwarded: %#v", rag.queries)
	}
}
