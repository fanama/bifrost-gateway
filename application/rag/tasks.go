package rag

import (
	"context"
	"strings"
	"time"

	"bridge-gateway/domain"
	"bridge-gateway/domain/errs"
	domainrag "bridge-gateway/domain/rag"
)

// taskJob keeps the uploaded bytes and stage artifacts in memory until the
// task settles, so a retry resumes from the failed stage and reuses what
// already succeeded. The task record itself is persisted by the TaskRepository.
type taskJob struct {
	projectID   string
	fileName    string
	contentType string
	content     []byte
	opts        IngestOptions
	state       *ingestState
}

// IngestAsync accepts an upload, records a queued task and runs the ingestion
// in the background. Callers poll Task or subscribe to the task stream.
func (s *Service) IngestAsync(
	ctx context.Context,
	projectID, fileName, contentType string,
	content []byte,
	opts IngestOptions,
) (*domainrag.IngestionTask, error) {
	if s.tasks == nil {
		return nil, errs.New(errs.CodeInternal, "ingestion task store is not configured")
	}
	projectID, fileName, err := validateUpload(projectID, fileName, content)
	if err != nil {
		return nil, err
	}
	task := newTask(s.now().UTC(), projectID, fileName, contentType, len(content))
	if err := task.Validate(); err != nil {
		return nil, err
	}
	if err := s.tasks.Create(ctx, &task); err != nil {
		return nil, err
	}
	s.saveJob(task.TaskID, &taskJob{
		projectID:   projectID,
		fileName:    fileName,
		contentType: contentType,
		content:     content,
		opts:        opts,
		state:       &ingestState{},
	})
	s.publishTask(task)
	s.launchTask(task.TaskID)
	return &task, nil
}

// Task returns one task of the caller's project.
func (s *Service) Task(ctx context.Context, projectID, taskID string) (*domainrag.IngestionTask, error) {
	if s.tasks == nil {
		return nil, errs.New(errs.CodeInternal, "ingestion task store is not configured")
	}
	task, err := s.tasks.Get(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	if task.ProjectID != trimProject(projectID) {
		return nil, domainrag.ErrTaskNotFound
	}
	return task, nil
}

// Tasks lists the ingestion tasks of the caller's project, newest first.
func (s *Service) Tasks(ctx context.Context, projectID string) ([]domainrag.IngestionTask, error) {
	if s.tasks == nil {
		return nil, errs.New(errs.CodeInternal, "ingestion task store is not configured")
	}
	projectID = trimProject(projectID)
	if projectID == "" {
		return nil, &domain.ValidationError{Fields: []string{"project_id"}}
	}
	tasks, err := s.tasks.ListByProject(ctx, projectID)
	if tasks == nil {
		tasks = []domainrag.IngestionTask{}
	}
	return tasks, err
}

// RetryTask requeues a failed task that can still succeed. The worker resumes
// from the stage the task reached instead of replaying the whole pipeline.
func (s *Service) RetryTask(ctx context.Context, projectID, taskID string) (*domainrag.IngestionTask, error) {
	task, err := s.Task(ctx, projectID, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != domainrag.TaskFailed {
		return nil, errs.New(errs.CodeConflict, "task is not failed")
	}
	if !task.Retryable || !s.hasJob(task.TaskID) {
		return nil, errs.New(errs.CodeConflict, "task cannot be retried")
	}
	retried := task.Retried(s.now().UTC())
	if err := s.tasks.Update(ctx, &retried); err != nil {
		return nil, err
	}
	s.publishTask(retried)
	s.launchTask(task.TaskID)
	return &retried, nil
}

// SubscribeTasks opens the task event stream of one project. The returned
// function cancels the subscription; a nil broker yields a closed channel.
func (s *Service) SubscribeTasks(projectID string) (<-chan domainrag.IngestionTask, func()) {
	if s.broker == nil {
		feed := make(chan domainrag.IngestionTask)
		close(feed)
		return feed, func() {}
	}
	return s.broker.Subscribe(trimProject(projectID))
}

func (s *Service) launchTask(taskID string) {
	go func() {
		s.workers <- struct{}{}
		defer func() { <-s.workers }()
		s.runTask(taskID)
	}()
}

func (s *Service) runTask(taskID string) {
	ctx := context.Background()
	task, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		return
	}
	job := s.job(taskID)
	if job == nil {
		s.failTask(ctx, taskID, errs.New(errs.CodeInternal, "upload payload is no longer available"))
		return
	}
	running := task.Started(s.now().UTC())
	s.saveTask(ctx, &running)
	observer := s.stageObserver(ctx, taskID)
	doc, err := s.ingestRun(ctx, job.projectID, job.fileName, job.contentType, job.content, job.opts, job.state, observer)
	if err != nil {
		s.failTask(ctx, taskID, err)
		return
	}
	done := running.Succeeded(doc.ChunkCount, doc.ID, s.now().UTC())
	s.saveTask(ctx, &done)
}

func (s *Service) stageObserver(ctx context.Context, taskID string) func(string) {
	return func(stage string) {
		current, err := s.tasks.Get(ctx, taskID)
		if err != nil {
			return
		}
		updated := current.At(stage, s.now().UTC())
		s.saveTask(ctx, &updated)
	}
}

func (s *Service) failTask(ctx context.Context, taskID string, cause error) {
	code := errs.CodeOf(cause)
	retryable := code != errs.CodeValidation && code != errs.CodeInvalidRequest
	current, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		return
	}
	failed := current.Failed(cause.Error(), retryable, s.now().UTC())
	s.saveTask(ctx, &failed)
}

func (s *Service) saveTask(ctx context.Context, task *domainrag.IngestionTask) {
	_ = s.tasks.Update(ctx, task)
	s.publishTask(*task)
}

func (s *Service) publishTask(task domainrag.IngestionTask) {
	if s.broker != nil {
		s.broker.Publish(task)
	}
}

func newTask(now time.Time, projectID, fileName, contentType string, size int) domainrag.IngestionTask {
	return domainrag.IngestionTask{
		TaskID:      domain.NewID(),
		ProjectID:   projectID,
		FileName:    fileName,
		ContentType: strings.TrimSpace(contentType),
		SizeBytes:   size,
		Status:      domainrag.TaskQueued,
		Stage:       domainrag.StageUpload,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

func (s *Service) saveJob(taskID string, job *taskJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[taskID] = job
}

func (s *Service) job(taskID string) *taskJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[taskID]
}

func (s *Service) hasJob(taskID string) bool {
	return s.job(taskID) != nil
}
