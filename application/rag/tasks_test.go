package rag

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	domainrag "bridge-gateway/domain/rag"
)

type failingExtractor struct{}

func (failingExtractor) Extract(context.Context, string, string, []byte) (string, error) {
	return "", errors.New("extractor unavailable")
}

type fakeTasks struct {
	mu    sync.Mutex
	items map[string]domainrag.IngestionTask
}

func newFakeTasks() *fakeTasks {
	return &fakeTasks{items: map[string]domainrag.IngestionTask{}}
}

func (f *fakeTasks) List(context.Context) ([]domainrag.IngestionTask, error) { return nil, nil }

func (f *fakeTasks) Get(_ context.Context, id string) (*domainrag.IngestionTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.items[id]
	if !ok {
		return nil, domainrag.ErrTaskNotFound
	}
	return &task, nil
}

func (f *fakeTasks) Create(_ context.Context, task *domainrag.IngestionTask) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[task.TaskID] = *task
	return nil
}

func (f *fakeTasks) Update(_ context.Context, task *domainrag.IngestionTask) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[task.TaskID] = *task
	return nil
}

func (f *fakeTasks) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.items, id)
	return nil
}

func (f *fakeTasks) ListByProject(_ context.Context, projectID string) ([]domainrag.IngestionTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domainrag.IngestionTask
	for _, task := range f.items {
		if task.ProjectID == projectID {
			out = append(out, task)
		}
	}
	return out, nil
}

type fakeBroker struct {
	mu    sync.Mutex
	feeds map[string]chan domainrag.IngestionTask
}

func newFakeBroker() *fakeBroker {
	return &fakeBroker{feeds: map[string]chan domainrag.IngestionTask{}}
}

func (f *fakeBroker) Publish(task domainrag.IngestionTask) {
	f.mu.Lock()
	feed := f.feeds[task.ProjectID]
	f.mu.Unlock()
	if feed == nil {
		return
	}
	select {
	case feed <- task:
	default:
	}
}

func (f *fakeBroker) Subscribe(projectID string) (<-chan domainrag.IngestionTask, func()) {
	feed := make(chan domainrag.IngestionTask, 32)
	f.mu.Lock()
	f.feeds[projectID] = feed
	f.mu.Unlock()
	return feed, func() {
		f.mu.Lock()
		delete(f.feeds, projectID)
		f.mu.Unlock()
	}
}

func waitTask(t *testing.T, tasks *fakeTasks, id string, want domainrag.TaskStatus) domainrag.IngestionTask {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		task, err := tasks.Get(context.Background(), id)
		if err == nil && task.Status == want {
			return *task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := tasks.Get(context.Background(), id)
	t.Fatalf("task %s did not reach %s: %#v", id, want, task)
	return domainrag.IngestionTask{}
}

func TestIngestAsyncRunsAndPublishesTransitions(t *testing.T) {
	service, _, chunks, _ := newTestService(t)
	tasks := newFakeTasks()
	service.WithTasks(tasks, newFakeBroker())
	feed, cancel := service.SubscribeTasks("p1")
	defer cancel()

	task, err := service.IngestAsync(context.Background(), "p1", "notes.txt", "text/plain",
		[]byte("The alpha project is called Orion."), IngestOptions{})
	if err != nil {
		t.Fatalf("ingest async: %v", err)
	}
	done := waitTask(t, tasks, task.TaskID, domainrag.TaskSucceeded)
	if done.ChunksIndexed != 1 || done.DocumentID == "" {
		t.Fatalf("unexpected task result: %#v", done)
	}
	if len(chunks.items[done.DocumentID]) != 1 {
		t.Fatalf("chunks not persisted: %#v", chunks.items)
	}
	select {
	case event := <-feed:
		if event.TaskID != task.TaskID {
			t.Fatalf("unexpected event: %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("no task event published")
	}
}

func TestRetryTaskResumesAfterExtractorRecovers(t *testing.T) {
	service, _, _, _ := newTestService(t)
	service.extractor = failingExtractor{}
	tasks := newFakeTasks()
	service.WithTasks(tasks, newFakeBroker())

	task, err := service.IngestAsync(context.Background(), "p1", "notes.txt", "text/plain",
		[]byte("alpha content"), IngestOptions{})
	if err != nil {
		t.Fatalf("ingest async: %v", err)
	}
	failed := waitTask(t, tasks, task.TaskID, domainrag.TaskFailed)
	if failed.Stage != domainrag.StageExtract || !failed.Retryable {
		t.Fatalf("unexpected failure: %#v", failed)
	}
	service.extractor = textExtractor{}
	retried, err := service.RetryTask(context.Background(), "p1", task.TaskID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Status != domainrag.TaskQueued {
		t.Fatalf("retry did not requeue: %#v", retried)
	}
	waitTask(t, tasks, task.TaskID, domainrag.TaskSucceeded)
}

func TestSearchAppliesScoreThreshold(t *testing.T) {
	service := newSettingsService(t, &domainrag.Settings{
		ProjectID: "p1", TopK: 4, ChunkSize: 100, ChunkOverlap: 0,
	})
	next := 0
	service.ids = func() string { next++; return "doc-" + string(rune('0'+next)) }
	ctx := context.Background()
	for name, text := range map[string]string{"alpha.txt": "alpha beta", "beta.txt": "beta gamma"} {
		if _, err := service.Ingest(ctx, "p1", name, "text/plain", []byte(text), IngestOptions{}); err != nil {
			t.Fatalf("ingest %s: %v", name, err)
		}
	}
	result, err := service.Search(ctx, "p1", "alpha", QueryOptions{ScoreThreshold: 0.5})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(result.Chunks) != 1 || result.Chunks[0].Chunk.FileName != "alpha.txt" {
		t.Fatalf("threshold not applied: %#v", result.Chunks)
	}
}

func TestIngestStoresParentTextAndGraph(t *testing.T) {
	ctx := context.Background()
	parentService := newSettingsService(t, &domainrag.Settings{
		ProjectID: "p1", TopK: 1, ChunkSize: 200, ChunkOverlap: 0,
		ChunkingMethod: domainrag.ChunkingParentChild,
	})
	if _, err := parentService.Ingest(ctx, "p1", "notes.txt", "text/plain",
		[]byte("alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau."), IngestOptions{}); err != nil {
		t.Fatalf("parent-child ingest: %v", err)
	}
	for _, chunk := range parentService.chunks.(*fakeChunks).items["doc-1"] {
		if chunk.ParentText == "" {
			t.Fatalf("parent text missing: %#v", chunk)
		}
	}

	graphService := newSettingsService(t, &domainrag.Settings{
		ProjectID: "p1", TopK: 1, ChunkSize: 500, ChunkOverlap: 0,
		ChunkingMethod: domainrag.ChunkingGraph,
	})
	if _, err := graphService.Ingest(ctx, "p1", "grc.txt", "text/plain",
		[]byte("La Banque Atlas emploie Davy Sieng."), IngestOptions{}); err != nil {
		t.Fatalf("graph ingest: %v", err)
	}
	chunks := graphService.chunks.(*fakeChunks).items["doc-1"]
	if len(chunks) == 0 || chunks[0].Graph == "" {
		t.Fatalf("graph not stored: %#v", chunks)
	}
}
