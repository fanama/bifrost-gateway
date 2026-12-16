package infrastructure

import (
	"sync"

	domainrag "bridge-gateway/domain/rag"
)

// RAGTaskBroker fans task transitions out to the SSE subscribers of the same
// project. Subscribers never block a worker: a full buffer drops the frame and
// the next transition carries the current state.
type RAGTaskBroker struct {
	mu   sync.Mutex
	subs map[string]map[chan domainrag.IngestionTask]struct{}
}

// NewRAGTaskBroker builds an empty in-process broker.
func NewRAGTaskBroker() *RAGTaskBroker {
	return &RAGTaskBroker{subs: map[string]map[chan domainrag.IngestionTask]struct{}{}}
}

// Publish sends the task to every subscriber of its project without blocking.
func (b *RAGTaskBroker) Publish(task domainrag.IngestionTask) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs[task.ProjectID] {
		select {
		case ch <- task:
		default:
		}
	}
}

// Subscribe opens a buffered channel for one project. The cancel function
// removes the subscriber and closes the channel exactly once.
func (b *RAGTaskBroker) Subscribe(projectID string) (<-chan domainrag.IngestionTask, func()) {
	ch := make(chan domainrag.IngestionTask, 32)
	b.mu.Lock()
	if b.subs[projectID] == nil {
		b.subs[projectID] = map[chan domainrag.IngestionTask]struct{}{}
	}
	b.subs[projectID][ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs[projectID], ch)
			if len(b.subs[projectID]) == 0 {
				delete(b.subs, projectID)
			}
			close(ch)
			b.mu.Unlock()
		})
	}
	return ch, cancel
}

var _ domainrag.TaskBroker = (*RAGTaskBroker)(nil)
