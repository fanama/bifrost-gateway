package rag

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"bridge-gateway/application"
	"bridge-gateway/domain"
	"bridge-gateway/handlers/httpx"
)

const (
	maxUploadBytes = 25 << 20
	maxBatchFiles  = 20
)

var errFileTooLarge = errors.New("file exceeds the upload limit")

// HandleDocuments serves GET (list) and POST (multipart upload, synchronous or
// asynchronous with ?async=true, or a batch in the `files` field) on
// /v1/rag/documents.
func (h *Handler) HandleDocuments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listDocuments(w, r)
	case http.MethodPost:
		h.uploadDocument(w, r)
	default:
		httpx.WriteMethodNotAllowed(w)
	}
}

func (h *Handler) listDocuments(w http.ResponseWriter, r *http.Request) {
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	docs, err := h.rag.Documents(r.Context(), projectID)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	if docs == nil {
		docs = []domain.Document{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs, "total": len(docs)})
}

func (h *Handler) uploadDocument(w http.ResponseWriter, r *http.Request) {
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "multipart form with a 'file' field is required")
		return
	}
	files := multipartFiles(r)
	if len(files) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "multipart form with a 'file' field is required")
		return
	}
	async := asyncRequested(r)
	if len(r.MultipartForm.File["files"]) > 0 {
		h.uploadBatch(w, r, projectID, files, async)
		return
	}
	h.uploadSingle(w, r, projectID, files[0], async)
}

func multipartFiles(r *http.Request) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	files := append([]*multipart.FileHeader{}, r.MultipartForm.File["file"]...)
	files = append(files, r.MultipartForm.File["files"]...)
	return files
}

// asyncRequested reads the `async` flag from the query or multipart form.
func asyncRequested(r *http.Request) bool {
	raw := strings.ToLower(strings.TrimSpace(r.FormValue("async")))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("async")))
	}
	switch raw {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (h *Handler) uploadSingle(w http.ResponseWriter, r *http.Request, projectID string, header *multipart.FileHeader, async bool) {
	content, err := readFilePart(header)
	if errors.Is(err, errFileTooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "file exceeds the upload limit")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "cannot read uploaded file")
		return
	}
	opts := application.RAGIngestOptions{EmbeddingModel: r.FormValue("model")}
	if async {
		h.writeIngestAsync(w, r, projectID, header, content, opts)
		return
	}
	doc, err := h.rag.Ingest(r.Context(), projectID, header.Filename, header.Header.Get("Content-Type"), content, opts)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (h *Handler) writeIngestAsync(w http.ResponseWriter, r *http.Request, projectID string, header *multipart.FileHeader, content []byte, opts application.RAGIngestOptions) {
	task, err := h.rag.IngestAsync(r.Context(), projectID, header.Filename, header.Header.Get("Content-Type"), content, opts)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

func readFilePart(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxUploadBytes {
		return nil, errFileTooLarge
	}
	if len(content) == 0 {
		return nil, errors.New("file is empty")
	}
	return content, nil
}

// HandleDocumentByID serves DELETE /v1/rag/documents/{id}.
func (h *Handler) HandleDocumentByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		httpx.WriteMethodNotAllowed(w)
		return
	}
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/rag/documents/")
	id = strings.Trim(id, "/")
	if id == "" || strings.Contains(id, "/") {
		httpx.WriteError(w, http.StatusNotFound, "document not found")
		return
	}
	if err := h.rag.DeleteDocument(r.Context(), projectID, id); err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
