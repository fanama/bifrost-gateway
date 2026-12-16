package web

import (
	"context"
	"net/http"
	"strings"

	domainrag "bridge-gateway/domain/rag"
)

// uploadStepView is one box of the ingestion progress SVG. State drives the
// colour class, Mark and StateLabel carry the state without relying on colour
// alone.
type uploadStepView struct {
	Label      string
	State      string
	StateLabel string
	Mark       string
	X          int
	CX         int
	EndX       int
	NextX      int
}

var uploadStageOrder = []struct {
	Key   string
	Label string
}{
	{domainrag.StageUpload, "Envoi"},
	{domainrag.StageExtract, "Extraction"},
	{domainrag.StageChunk, "Découpage"},
	{domainrag.StageEmbed, "Embedding"},
	{domainrag.StageIndex, "Indexation"},
}

func uploadStageLabel(stage string) string {
	for _, item := range uploadStageOrder {
		if item.Key == stage {
			return item.Label
		}
	}
	return stage
}

// uploadSteps maps the task status and stage to the five step boxes: stages
// before the current one are done, the current one is active (or failed), the
// rest stay pending.
func uploadSteps(task *domainrag.IngestionTask) []uploadStepView {
	reached := 0
	for i, item := range uploadStageOrder {
		if item.Key == task.Stage {
			reached = i
			break
		}
	}
	steps := make([]uploadStepView, 0, len(uploadStageOrder))
	for i, item := range uploadStageOrder {
		state, mark, label := stepState(task, i, reached)
		x := 12 + i*130
		steps = append(steps, uploadStepView{
			Label: item.Label, State: state, StateLabel: label, Mark: mark,
			X: x, CX: x + 58, EndX: x + 118, NextX: x + 128,
		})
	}
	return steps
}

func stepState(task *domainrag.IngestionTask, index, reached int) (state, mark, label string) {
	switch {
	case task.Status == domainrag.TaskSucceeded || index < reached:
		return "ragu-done", "✓", "terminé"
	case index > reached:
		return "ragu-pending", "•", "en attente"
	case task.Status == domainrag.TaskFailed:
		return "ragu-failed", "✗", "échec"
	default:
		return "ragu-active", "…", "en cours"
	}
}

func uploadStatusLabel(task *domainrag.IngestionTask) string {
	switch task.Status {
	case domainrag.TaskSucceeded:
		return "terminé"
	case domainrag.TaskFailed:
		return "échec à l'étape « " + uploadStageLabel(task.Stage) + " »"
	case domainrag.TaskRunning:
		return "en cours : " + uploadStageLabel(task.Stage)
	default:
		return "en attente"
	}
}

// renderUploadProgress renders the step SVG, the retry button on failure and,
// once the task succeeded, refreshes the document list out of band.
func (s *ragController) renderUploadProgress(w http.ResponseWriter, r *http.Request, pid string, task *domainrag.IngestionTask) {
	data := map[string]any{
		"Task":        task,
		"ProjectID":   pid,
		"Steps":       uploadSteps(task),
		"StatusLabel": uploadStatusLabel(task),
		"Done":        task.IsTerminal(),
	}
	if task.Status == domainrag.TaskSucceeded {
		data["Docs"] = s.documentsData(r.Context(), pid, "Document « "+task.FileName+" » indexé.")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	s.render(w, "rag_upload_progress", data)
}

func (s *ragController) documentsData(ctx context.Context, pid, message string) map[string]any {
	docs, err := s.rag.Documents(ctx, pid)
	if err != nil {
		return nil
	}
	return map[string]any{
		"Documents":         docs,
		"Message":           message,
		"SelectedProjectID": pid,
	}
}

// uploadStatus serves the polling request of the progress fragment.
func (s *ragController) uploadStatus(w http.ResponseWriter, r *http.Request) {
	pid := strings.TrimSpace(r.URL.Query().Get("project_id"))
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	task, err := s.rag.Task(r.Context(), pid, taskID)
	if err != nil {
		s.renderToast(w, "#rag-upload-status", ragErrorMessage(err))
		return
	}
	s.renderUploadProgress(w, r, pid, task)
}

// uploadRetry requeues a failed upload from the stage it reached.
func (s *ragController) uploadRetry(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderToast(w, "#rag-upload-status", "requête invalide")
		return
	}
	pid := strings.TrimSpace(r.FormValue("project_id"))
	taskID := strings.TrimSpace(r.FormValue("task_id"))
	task, err := s.rag.RetryTask(r.Context(), pid, taskID)
	if err != nil {
		s.renderToast(w, "#rag-upload-status", ragErrorMessage(err))
		return
	}
	s.renderUploadProgress(w, r, pid, task)
}
