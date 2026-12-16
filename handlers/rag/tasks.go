package rag

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"bridge-gateway/domain"
	"bridge-gateway/handlers/httpx"
)

const taskHeartbeatInterval = 15 * time.Second

// HandleTasks serves GET /v1/rag/tasks: the project's ingestion tasks.
func (h *Handler) HandleTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteMethodNotAllowed(w)
		return
	}
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	tasks, err := h.rag.Tasks(r.Context(), projectID)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "total": len(tasks)})
}

// HandleTaskByID serves GET /v1/rag/tasks/{id} and
// POST /v1/rag/tasks/{id}/retry.
func (h *Handler) HandleTaskByID(w http.ResponseWriter, r *http.Request) {
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/rag/tasks/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		httpx.WriteError(w, http.StatusNotFound, "ingestion task not found")
		return
	}
	if len(parts) == 2 && parts[1] == "retry" {
		h.retryTask(w, r, projectID, parts[0])
		return
	}
	if len(parts) != 1 {
		httpx.WriteError(w, http.StatusNotFound, "ingestion task not found")
		return
	}
	if r.Method != http.MethodGet {
		httpx.WriteMethodNotAllowed(w)
		return
	}
	task, err := h.rag.Task(r.Context(), projectID, parts[0])
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) retryTask(w http.ResponseWriter, r *http.Request, projectID, taskID string) {
	if r.Method != http.MethodPost {
		httpx.WriteMethodNotAllowed(w)
		return
	}
	task, err := h.rag.RetryTask(r.Context(), projectID, taskID)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

// HandleTaskStream serves GET /v1/rag/tasks/stream as Server-Sent Events: a
// snapshot of the project's tasks, then every transition as a `task` event and
// a keep-alive comment every 15 s.
func (h *Handler) HandleTaskStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteMethodNotAllowed(w)
		return
	}
	projectID, ok := h.scope(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	feed, cancel := h.rag.SubscribeTasks(projectID)
	defer cancel()
	snapshot, err := h.rag.Tasks(r.Context(), projectID)
	if err != nil {
		httpx.WriteDomainError(w, err)
		return
	}
	prepareTaskSSE(w)
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	if !writeTaskEvent(w, flusher, "snapshot", map[string]any{"tasks": snapshot, "total": len(snapshot)}) {
		return
	}
	pumpTaskStream(w, r, flusher, feed)
}

func pumpTaskStream(w io.Writer, r *http.Request, flusher http.Flusher, feed <-chan domain.IngestionTask) {
	ticker := time.NewTicker(taskHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case task, open := <-feed:
			if !open || !writeTaskEvent(w, flusher, "task", task) {
				return
			}
		case <-ticker.C:
			if !writeSSE(w, flusher, ": keep-alive\n\n") {
				return
			}
		}
	}
}

func prepareTaskSSE(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.WriteHeader(http.StatusOK)
}

func writeTaskEvent(w io.Writer, flusher http.Flusher, event string, payload any) bool {
	raw, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	return writeSSE(w, flusher, fmt.Sprintf("event: %s\ndata: %s\n\n", event, raw))
}

func writeSSE(w io.Writer, flusher http.Flusher, frame string) bool {
	if _, err := io.WriteString(w, frame); err != nil {
		return false
	}
	flusher.Flush()
	return true
}
