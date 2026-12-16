package rag

import (
	"context"
	"strings"
	"time"

	"bridge-gateway/domain/errs"
	"bridge-gateway/domain/shared"
)

// TaskStatus is the lifecycle of one asynchronous ingestion task.
type TaskStatus string

const (
	TaskQueued    TaskStatus = "queued"
	TaskRunning   TaskStatus = "running"
	TaskSucceeded TaskStatus = "succeeded"
	TaskFailed    TaskStatus = "failed"
)

// Ingestion stages, in pipeline order. A failed task keeps the stage it
// reached, so a retry resumes there instead of replaying the whole pipeline.
const (
	StageUpload  = "upload"
	StageExtract = "extract"
	StageChunk   = "chunk"
	StageEmbed   = "embed"
	StageIndex   = "index"
)

// IngestionTask records one asynchronous upload, its progress and, once
// settled, why it failed and whether a retry may succeed.
type IngestionTask struct {
	TaskID        string     `json:"task_id"`
	ProjectID     string     `json:"project_id"`
	FileName      string     `json:"file_name"`
	ContentType   string     `json:"content_type,omitempty"`
	SizeBytes     int        `json:"size_bytes"`
	Status        TaskStatus `json:"status"`
	Stage         string     `json:"stage"`
	ChunksIndexed int        `json:"chunks_indexed"`
	DocumentID    string     `json:"document_id,omitempty"`
	Attempts      int        `json:"attempts"`
	Error         string     `json:"error,omitempty"`
	Retryable     bool       `json:"retryable"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Validate enforces the identity rules shared by every task adapter.
func (t *IngestionTask) Validate() error {
	var missing []string
	if strings.TrimSpace(t.TaskID) == "" {
		missing = append(missing, "task_id")
	}
	if strings.TrimSpace(t.ProjectID) == "" {
		missing = append(missing, "project_id")
	}
	if strings.TrimSpace(t.FileName) == "" {
		missing = append(missing, "file_name")
	}
	if len(missing) > 0 {
		return &errs.ValidationError{Fields: missing}
	}
	return nil
}

// IsTerminal reports whether the task settled and will not move on its own.
func (t IngestionTask) IsTerminal() bool {
	return t.Status == TaskSucceeded || t.Status == TaskFailed
}

// Started marks the task as being worked on and counts the attempt.
func (t IngestionTask) Started(now time.Time) IngestionTask {
	t.Status = TaskRunning
	t.Attempts++
	t.Error = ""
	t.Retryable = false
	t.UpdatedAt = now
	return t
}

// At records the stage being worked on.
func (t IngestionTask) At(stage string, now time.Time) IngestionTask {
	t.Stage = stage
	t.UpdatedAt = now
	return t
}

// Succeeded marks the task as indexed and records the document it produced.
func (t IngestionTask) Succeeded(chunks int, documentID string, now time.Time) IngestionTask {
	t.Status = TaskSucceeded
	t.ChunksIndexed = chunks
	t.DocumentID = documentID
	t.Error = ""
	t.Retryable = false
	t.UpdatedAt = now
	return t
}

// Failed marks the task as failed, keeping the reason and whether a retry may
// help.
func (t IngestionTask) Failed(reason string, retryable bool, now time.Time) IngestionTask {
	t.Status = TaskFailed
	t.Error = reason
	t.Retryable = retryable
	t.UpdatedAt = now
	return t
}

// Retried puts a failed task back in the queue starting at the stage reached.
func (t IngestionTask) Retried(now time.Time) IngestionTask {
	t.Status = TaskQueued
	t.Error = ""
	t.Retryable = false
	t.Attempts = 0
	t.UpdatedAt = now
	return t
}

// TaskRepository persists ingestion tasks.
type TaskRepository interface {
	shared.UpdatableRepository[IngestionTask]
	ListByProject(ctx context.Context, projectID string) ([]IngestionTask, error)
}

// TaskBroker publishes task transitions to SSE subscribers and filters them by
// project so a token only sees its own tasks.
type TaskBroker interface {
	Publish(task IngestionTask)
	Subscribe(projectID string) (<-chan IngestionTask, func())
}

// ErrTaskNotFound is returned when a task does not exist or belongs to another
// project.
var ErrTaskNotFound = errs.New(errs.CodeNotFound, "ingestion task not found")
