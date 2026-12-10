package task

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func newTestRepository(t *testing.T) *Repository {
	t.Helper()
	repo, err := OpenRepository(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("OpenRepository() error = %v", err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	if _, err := repo.db.Exec(`INSERT INTO users(session_id,national_code,phone_number) VALUES(?,?,?)`, "session-1", "0012345678", "+989120000000"); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	return repo
}

func TestCreateReservedTaskRejectsUnknownSession(t *testing.T) {
	repo := newTestRepository(t)
	if _, err := repo.CreateReservedTask(context.Background(), "task-1", "unknown"); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("CreateReservedTask() error = %v, want ErrInvalidSession", err)
	}
}

func TestCreateReservedTaskAllowsOnlyOneConcurrentUpload(t *testing.T) {
	repo := newTestRepository(t)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, id := range []string{"task-a", "task-b"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			<-start
			_, err := repo.CreateReservedTask(context.Background(), id, "session-1")
			errs <- err
		}(id)
	}
	close(start)
	wg.Wait()
	close(errs)

	var successes, conflicts int
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrUploadInFlight):
			conflicts++
		default:
			t.Fatalf("CreateReservedTask() unexpected error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("got %d successes and %d conflicts, want one of each", successes, conflicts)
	}
}

func TestUploadAndProcessingStatusesAreIndependentAndReservationLastsUntilCompletion(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	if _, err := repo.CreateReservedTask(ctx, "task-1", "session-1"); err != nil {
		t.Fatalf("CreateReservedTask() error = %v", err)
	}
	if err := repo.FinishUpload(ctx, "task-1", "/tmp/task-1.xlsx", UploadCompleted, StatusPending); err != nil {
		t.Fatalf("FinishUpload() error = %v", err)
	}
	if err := repo.UpdateProcessingStatus(ctx, "task-1", StatusProcessing); err != nil {
		t.Fatalf("UpdateProcessingStatus() error = %v", err)
	}

	got, err := repo.Get(ctx, "task-1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.UploadStatus != UploadCompleted || got.ProcessingStatus != StatusProcessing {
		t.Fatalf("got upload=%q processing=%q, want completed/processing", got.UploadStatus, got.ProcessingStatus)
	}
	if _, err := repo.CreateReservedTask(ctx, "task-2", "session-1"); !errors.Is(err, ErrUploadInFlight) {
		t.Fatalf("CreateReservedTask() error = %v, want ErrUploadInFlight while processing", err)
	}
	if err := repo.UpdateProcessingStatus(ctx, "task-1", StatusCompleted); err != nil {
		t.Fatalf("UpdateProcessingStatus() error = %v", err)
	}
	if _, err := repo.CreateReservedTask(ctx, "task-2", "session-1"); err != nil {
		t.Fatalf("reservation was not released after processing completed: %v", err)
	}
}

func TestGetMissingTask(t *testing.T) {
	repo := newTestRepository(t)
	if _, err := repo.Get(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
}
