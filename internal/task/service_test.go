package task

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

type testDispatcher struct {
	accept bool
	ids    []string
}

func (d *testDispatcher) TrySubmit(id string) bool {
	d.ids = append(d.ids, id)
	return d.accept
}

func newTestService(t *testing.T, accept bool) (*Repository, *Service, *testDispatcher, string) {
	t.Helper()
	repo := newTestRepository(t)
	dir := t.TempDir()
	dispatcher := &testDispatcher{accept: accept}
	return repo, NewService(repo, dispatcher, dir), dispatcher, dir
}

func TestUploadAcceptedSavesFileAndCreatesTask(t *testing.T) {
	repo, service, dispatcher, dir := newTestService(t, true)
	ctx := context.Background()
	got, err := service.Upload(ctx, "session-1", "records.xlsx", strings.NewReader("sample workbook"))
	if err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if got.UploadStatus != UploadCompleted || got.ProcessingStatus != StatusPending {
		t.Fatalf("got upload=%q processing=%q, want completed/pending", got.UploadStatus, got.ProcessingStatus)
	}
	if got.FilePath == "" || filepath.Dir(got.FilePath) != dir {
		t.Fatalf("unexpected saved file path %q", got.FilePath)
	}
	contents, err := os.ReadFile(got.FilePath)
	if err != nil {
		t.Fatalf("read uploaded file: %v", err)
	}
	if string(contents) != "sample workbook" {
		t.Fatalf("file contents = %q, want sample workbook", contents)
	}
	if len(dispatcher.ids) != 1 || dispatcher.ids[0] != got.ID {
		t.Fatalf("dispatched IDs = %v, want [%s]", dispatcher.ids, got.ID)
	}
	if _, err := repo.Get(ctx, got.ID); err != nil {
		t.Fatalf("Get() created task error = %v", err)
	}
}

func TestUploadQueueFullFailsTaskAndReleasesReservation(t *testing.T) {
	repo, service, dispatcher, dir := newTestService(t, false)
	_, err := service.Upload(context.Background(), "session-1", "records.xlsx", strings.NewReader("sample workbook"))
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("Upload() error = %v, want ErrQueueFull", err)
	}
	if len(dispatcher.ids) != 1 {
		t.Fatalf("TrySubmit called %d times, want once", len(dispatcher.ids))
	}
	failed, err := repo.Get(context.Background(), dispatcher.ids[0])
	if err != nil {
		t.Fatalf("Get() failed task error = %v", err)
	}
	if failed.UploadStatus != UploadFailed || failed.ProcessingStatus != StatusFailed {
		t.Fatalf("got upload=%q processing=%q, want failed/failed", failed.UploadStatus, failed.ProcessingStatus)
	}
	if failed.FilePath != "" {
		t.Fatalf("failed task file path = %q, want empty", failed.FilePath)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read upload directory: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("queue-full upload left files behind: %v", entries)
	}
	if _, err := repo.CreateReservedTask(context.Background(), "task-after-full", "session-1"); err != nil {
		t.Fatalf("session reservation not released after queue full: %v", err)
	}
}

func TestUploadRejectsUnsupportedExtension(t *testing.T) {
	_, service, dispatcher, _ := newTestService(t, true)
	if _, err := service.Upload(context.Background(), "session-1", "records.csv", strings.NewReader("data")); !errors.Is(err, fiber.ErrBadRequest) {
		t.Fatalf("Upload() error = %v, want bad request", err)
	}
	if len(dispatcher.ids) != 0 {
		t.Fatalf("unsupported file was dispatched: %v", dispatcher.ids)
	}
}

func TestConcurrentUploadsFromTwoTabsShareSessionReservation(t *testing.T) {
	_, service, dispatcher, _ := newTestService(t, true)
	releaseFirstUpload := make(chan struct{})
	firstReadStarted := make(chan struct{})
	firstResult := make(chan struct {
		task Task
		err  error
	}, 1)

	go func() {
		task, err := service.Upload(context.Background(), "session-1", "tab-one.xlsx", &blockingReader{
			started: firstReadStarted,
			release: releaseFirstUpload,
		})
		firstResult <- struct {
			task Task
			err  error
		}{task: task, err: err}
	}()

	select {
	case <-firstReadStarted:
	case <-time.After(5 * time.Second):
		close(releaseFirstUpload)
		t.Fatal("first tab did not reach file saving")
	}

	// The first upload is paused during file I/O while still holding the reservation.
	if _, err := service.Upload(context.Background(), "session-1", "tab-two.xlsx", strings.NewReader("second upload")); !errors.Is(err, ErrUploadInFlight) {
		close(releaseFirstUpload)
		t.Fatalf("second tab Upload() error = %v, want ErrUploadInFlight", err)
	}
	close(releaseFirstUpload)

	select {
	case result := <-firstResult:
		if result.err != nil {
			t.Fatalf("first tab Upload() error = %v", result.err)
		}
		if result.task.UploadStatus != UploadCompleted || result.task.ProcessingStatus != StatusPending {
			t.Fatalf("first tab task statuses = %q/%q, want completed/pending", result.task.UploadStatus, result.task.ProcessingStatus)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first tab upload did not finish after file saving resumed")
	}
	if len(dispatcher.ids) != 1 {
		t.Fatalf("dispatched %d tasks, want exactly one", len(dispatcher.ids))
	}
}

type blockingReader struct {
	started chan<- struct{}
	release <-chan struct{}
	read    bool
}

func (r *blockingReader) Read(p []byte) (int, error) {
	if r.read {
		return 0, io.EOF
	}
	r.read = true
	close(r.started)
	<-r.release
	n := copy(p, "first upload")
	return n, io.EOF
}
