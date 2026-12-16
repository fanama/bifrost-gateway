package infrastructure

import (
	"context"
	"database/sql"
	"sort"

	domainrag "bridge-gateway/domain/rag"
)

// RAGTaskStore implements domainrag.TaskRepository on SQLite. Tasks share the
// generic two-column layout, keyed by task_id.
type RAGTaskStore struct {
	*Adapter[domainrag.IngestionTask]
}

// NewRAGTaskStore opens the ingestion task table.
func NewRAGTaskStore(db *sql.DB) *RAGTaskStore {
	idOf := func(task *domainrag.IngestionTask) string { return task.TaskID }
	inner := NewSQLStore[domainrag.IngestionTask](db, TableRAGTasks, idOf)
	return &RAGTaskStore{Adapter: NewAdapter(inner, idOf, domainrag.ErrTaskNotFound, nil)}
}

// ListByProject returns a project's tasks, newest first.
func (s *RAGTaskStore) ListByProject(ctx context.Context, projectID string) ([]domainrag.IngestionTask, error) {
	items, err := s.Store().WhereSQL(ctx, `json_extract(payload, '$.project_id') = ?`, projectID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].TaskID < items[j].TaskID
	})
	return items, nil
}

var _ domainrag.TaskRepository = (*RAGTaskStore)(nil)
