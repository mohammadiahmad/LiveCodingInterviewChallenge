package worker

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"LiveCodingInterviewChallenge/internal/task"
)

func newWorkerTestRepository(t *testing.T) *task.Repository {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "tasks.db")
	repo, err := task.OpenRepository(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenRepository() error = %v", err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	seedDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open test database for user seed: %v", err)
	}
	if _, err := seedDB.Exec(`INSERT INTO users(session_id,national_code,phone_number) VALUES(?,?,?)`, "worker-session", "0012345678", "+989120000000"); err != nil {
		seedDB.Close()
		t.Fatalf("insert test user: %v", err)
	}
	if err := seedDB.Close(); err != nil {
		t.Fatalf("close test seed database: %v", err)
	}
	return repo
}

func createPendingTask(t *testing.T, repo *task.Repository, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := repo.CreateReservedTask(ctx, id, "worker-session"); err != nil {
		t.Fatalf("CreateReservedTask(%s) error = %v", id, err)
	}
	if err := repo.FinishUpload(ctx, id, "/tmp/"+id+".xlsx", task.UploadCompleted, task.StatusPending); err != nil {
		t.Fatalf("FinishUpload(%s) error = %v", id, err)
	}
}

func TestPoolProcessesTaskAndMarksCompleted(t *testing.T) {
	repo := newWorkerTestRepository(t)
	createPendingTask(t, repo, "task-complete")
	processed := make(chan task.Task, 1)
	pool := NewPool(context.Background(), repo, 1, 1, func(_ context.Context, got task.Task) error {
		processed <- got
		return nil
	})
	t.Cleanup(pool.Shutdown)
	if !pool.TrySubmit("task-complete") {
		t.Fatal("TrySubmit() returned false for available queue")
	}
	pool.Shutdown()

	select {
	case got := <-processed:
		if got.ID != "task-complete" || got.ProcessingStatus != task.StatusProcessing {
			t.Fatalf("processor received task %+v, want task-complete in processing state", got)
		}
	default:
		t.Fatal("processor was not called")
	}
	got, err := repo.Get(context.Background(), "task-complete")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ProcessingStatus != task.StatusCompleted {
		t.Fatalf("processing status = %q, want %q", got.ProcessingStatus, task.StatusCompleted)
	}
}

func TestPoolMarksProcessorFailure(t *testing.T) {
	repo := newWorkerTestRepository(t)
	createPendingTask(t, repo, "task-failed")
	pool := NewPool(context.Background(), repo, 1, 1, func(context.Context, task.Task) error {
		return errors.New("processing failed")
	})
	t.Cleanup(pool.Shutdown)
	if !pool.TrySubmit("task-failed") {
		t.Fatal("TrySubmit() returned false for available queue")
	}
	pool.Shutdown()
	got, err := repo.Get(context.Background(), "task-failed")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ProcessingStatus != task.StatusFailed {
		t.Fatalf("processing status = %q, want %q", got.ProcessingStatus, task.StatusFailed)
	}
}

func TestPoolRejectsSubmissionsWhenBoundedQueueIsFullAndDrainsOnShutdown(t *testing.T) {
	repo := newWorkerTestRepository(t)
	for _, id := range []string{"task-one", "task-two", "task-three"} {
		createPendingTask(t, repo, id)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var releaseOnce sync.Once
	pool := NewPool(context.Background(), repo, 1, 1, func(context.Context, task.Task) error {
		startedOnce.Do(func() { close(started) })
		<-release
		return nil
	})
	t.Cleanup(pool.Shutdown)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })

	if !pool.TrySubmit("task-one") {
		t.Fatal("first TrySubmit() returned false")
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not begin processing the first task")
	}
	if !pool.TrySubmit("task-two") {
		t.Fatal("second TrySubmit() returned false before queue filled")
	}
	if pool.TrySubmit("task-three") {
		t.Fatal("TrySubmit() returned true when the bounded queue was full")
	}

	releaseOnce.Do(func() { close(release) })
	pool.Shutdown()
	for _, id := range []string{"task-one", "task-two"} {
		got, err := repo.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("Get(%s) error = %v", id, err)
		}
		if got.ProcessingStatus != task.StatusCompleted {
			t.Fatalf("task %s status = %q, want completed", id, got.ProcessingStatus)
		}
	}
	third, err := repo.Get(context.Background(), "task-three")
	if err != nil {
		t.Fatalf("Get(task-three) error = %v", err)
	}
	if third.ProcessingStatus != task.StatusPending {
		t.Fatalf("rejected task status = %q, want pending", third.ProcessingStatus)
	}
}

func TestPoolRejectsSubmissionsAfterShutdown(t *testing.T) {
	repo := newWorkerTestRepository(t)
	pool := NewPool(context.Background(), repo, 1, 1, nil)
	pool.Shutdown()
	pool.Shutdown()
	if pool.TrySubmit("task-after-shutdown") {
		t.Fatal("TrySubmit() accepted a task after shutdown")
	}
}
