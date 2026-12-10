package task

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

type blockingFileStore struct {
	started chan struct{}
	release <-chan struct{}
}

func (s blockingFileStore) Save(path string, src io.Reader) error {
	close(s.started)
	<-s.release
	return (localFileStore{}).Save(path, src)
}

func TestUploadHTTPConcurrentTabsSameSession(t *testing.T) {
	repo := newTestRepository(t)
	releaseSave := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSave) }) }
	t.Cleanup(release)

	fileSaveStarted := make(chan struct{})
	dispatcher := &testDispatcher{accept: true}
	service := NewServiceWithFileStore(repo, dispatcher, t.TempDir(), blockingFileStore{
		started: fileSaveStarted,
		release: releaseSave,
	})
	app := newTestHandlerApp(service)
	type result struct {
		response *http.Response
		err      error
	}
	firstDone := make(chan result, 1)
	go func() {
		response, err := app.Test(newMultipartUploadRequest(t, "session-1", "tab-one.xlsx"), -1)
		firstDone <- result{response: response, err: err}
	}()

	select {
	case <-fileSaveStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first tab did not reach the file store")
	}

	// This request represents a second browser tab using the same session cookie/header.
	secondResponse, err := app.Test(newMultipartUploadRequest(t, "session-1", "tab-two.xlsx"), -1)
	if err != nil {
		t.Fatalf("second tab request error = %v", err)
	}
	secondResponse.Body.Close()
	if secondResponse.StatusCode != fiber.StatusConflict {
		t.Fatalf("second tab status = %d, want %d", secondResponse.StatusCode, fiber.StatusConflict)
	}

	release()
	select {
	case first := <-firstDone:
		if first.err != nil {
			t.Fatalf("first tab request error = %v", first.err)
		}
		defer first.response.Body.Close()
		if first.response.StatusCode != fiber.StatusAccepted {
			t.Fatalf("first tab status = %d, want %d", first.response.StatusCode, fiber.StatusAccepted)
		}
		var accepted Task
		if err := json.NewDecoder(first.response.Body).Decode(&accepted); err != nil {
			t.Fatalf("decode first tab response: %v", err)
		}
		if accepted.UploadStatus != UploadCompleted || accepted.ProcessingStatus != StatusPending {
			t.Fatalf("first tab task statuses = %q/%q, want completed/pending", accepted.UploadStatus, accepted.ProcessingStatus)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first tab request did not complete after file saving resumed")
	}
	if len(dispatcher.ids) != 1 {
		t.Fatalf("dispatched %d tasks, want one accepted upload", len(dispatcher.ids))
	}
	if got, err := repo.Get(context.Background(), dispatcher.ids[0]); err != nil || got.UploadStatus != UploadCompleted {
		t.Fatalf("persisted accepted task = %+v, error = %v", got, err)
	}
}
