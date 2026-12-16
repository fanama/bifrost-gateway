package rag

import (
	"fmt"
	"mime/multipart"
	"net/http"

	"bridge-gateway/application"
	"bridge-gateway/handlers/httpx"
)

// batchItem is one file's outcome in a 207 Multi-Status batch response.
type batchItem struct {
	FileName      string `json:"file_name"`
	Status        string `json:"status"`
	SizeBytes     int    `json:"size_bytes"`
	TaskID        string `json:"task_id,omitempty"`
	DocumentID    string `json:"document_id,omitempty"`
	ChunksIndexed int    `json:"chunks_indexed,omitempty"`
	Error         string `json:"error,omitempty"`
}

// uploadBatch ingests every file of a `files` batch, each on its own: a refused
// file never fails the others and the answer is 207 with one item per file.
func (h *Handler) uploadBatch(w http.ResponseWriter, r *http.Request, projectID string, files []*multipart.FileHeader, async bool) {
	if len(files) > maxBatchFiles {
		httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("a batch accepts at most %d files", maxBatchFiles))
		return
	}
	items := make([]batchItem, 0, len(files))
	counts := map[string]int{}
	for _, header := range files {
		item := h.batchIngest(r, projectID, header, async)
		counts[item.Status]++
		items = append(items, item)
	}
	writeJSON(w, http.StatusMultiStatus, map[string]any{
		"results":  items,
		"indexed":  counts["succeeded"],
		"queued":   counts["queued"],
		"failed":   counts["failed"],
		"rejected": counts["rejected"],
		"message":  fmt.Sprintf("%d file(s) processed.", len(items)),
	})
}

func (h *Handler) batchIngest(r *http.Request, projectID string, header *multipart.FileHeader, async bool) batchItem {
	item := batchItem{FileName: header.Filename, SizeBytes: int(header.Size)}
	content, err := readFilePart(header)
	if err != nil {
		item.Status = "rejected"
		item.Error = err.Error()
		return item
	}
	opts := application.RAGIngestOptions{EmbeddingModel: r.FormValue("model")}
	if async {
		task, err := h.rag.IngestAsync(r.Context(), projectID, header.Filename, header.Header.Get("Content-Type"), content, opts)
		if err != nil {
			item.Status = "rejected"
			item.Error = err.Error()
			return item
		}
		item.Status = "queued"
		item.TaskID = task.TaskID
		return item
	}
	doc, err := h.rag.Ingest(r.Context(), projectID, header.Filename, header.Header.Get("Content-Type"), content, opts)
	if err != nil {
		item.Status = "rejected"
		item.Error = err.Error()
		return item
	}
	item.Status = "succeeded"
	item.DocumentID = doc.ID
	item.ChunksIndexed = doc.ChunkCount
	item.SizeBytes = doc.SizeBytes
	return item
}
