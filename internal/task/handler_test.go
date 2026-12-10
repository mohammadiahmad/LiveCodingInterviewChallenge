package task

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func newTestHandlerApp(service *Service) *fiber.App {
	app := fiber.New()
	RegisterRoutes(app, NewHandler(service))
	return app
}

func newMultipartUploadRequest(t *testing.T, session, filename string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write([]byte("sample workbook data")); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tasks/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if session != "" {
		req.Header.Set("X-Session-ID", session)
	}
	return req
}

func TestHandlerUploadRequiresSession(t *testing.T) {
	_, service, _, _ := newTestService(t, true)
	response, err := newTestHandlerApp(service).Test(newMultipartUploadRequest(t, "", "records.xlsx"))
	if err != nil {
		t.Fatalf("app.Test() error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.StatusCode, fiber.StatusUnauthorized)
	}
}

func TestHandlerUploadRequiresFile(t *testing.T) {
	_, service, _, _ := newTestService(t, true)
	req := httptest.NewRequest(http.MethodPost, "/tasks/upload", nil)
	req.Header.Set("X-Session-ID", "session-1")
	response, err := newTestHandlerApp(service).Test(req)
	if err != nil {
		t.Fatalf("app.Test() missing file error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("status without file = %d, want %d", response.StatusCode, fiber.StatusBadRequest)
	}
}

func TestHandlerUploadMapsInvalidSessionToUnauthorized(t *testing.T) {
	_, service, _, _ := newTestService(t, true)
	response, err := newTestHandlerApp(service).Test(newMultipartUploadRequest(t, "unknown-session", "records.xlsx"))
	if err != nil {
		t.Fatalf("app.Test() error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.StatusCode, fiber.StatusUnauthorized)
	}
}

func TestHandlerUploadReturnsAcceptedTask(t *testing.T) {
	_, service, _, dir := newTestService(t, true)
	response, err := newTestHandlerApp(service).Test(newMultipartUploadRequest(t, "session-1", "records.xlsx"))
	if err != nil {
		t.Fatalf("app.Test() error = %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != fiber.StatusAccepted {
		t.Fatalf("status = %d, want %d", response.StatusCode, fiber.StatusAccepted)
	}
	var got Task
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		t.Fatalf("decode response task: %v", err)
	}
	if got.ID == "" || got.UploadStatus != UploadCompleted || got.ProcessingStatus != StatusPending {
		t.Fatalf("unexpected response task: %+v", got)
	}
	if filepath.Dir(got.FilePath) != dir {
		t.Fatalf("file path = %q, want path under %q", got.FilePath, dir)
	}
}

func TestHandlerUploadMapsActiveSessionAndQueueFull(t *testing.T) {
	t.Run("active upload", func(t *testing.T) {
		repo, service, _, _ := newTestService(t, true)
		if _, err := repo.CreateReservedTask(t.Context(), "already-active", "session-1"); err != nil {
			t.Fatalf("CreateReservedTask() error = %v", err)
		}
		response, err := newTestHandlerApp(service).Test(newMultipartUploadRequest(t, "session-1", "records.xlsx"))
		if err != nil {
			t.Fatalf("app.Test() error = %v", err)
		}
		defer response.Body.Close()
		if response.StatusCode != fiber.StatusConflict {
			t.Fatalf("status = %d, want %d", response.StatusCode, fiber.StatusConflict)
		}
	})

	t.Run("queue full", func(t *testing.T) {
		_, service, _, _ := newTestService(t, false)
		response, err := newTestHandlerApp(service).Test(newMultipartUploadRequest(t, "session-1", "records.xlsx"))
		if err != nil {
			t.Fatalf("app.Test() error = %v", err)
		}
		defer response.Body.Close()
		if response.StatusCode != fiber.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", response.StatusCode, fiber.StatusServiceUnavailable)
		}
	})
}

func TestHandlerGetTaskStatusesAndNotFound(t *testing.T) {
	_, service, _, _ := newTestService(t, true)
	ctx := t.Context()
	created, err := service.Upload(ctx, "session-1", "records.xlsx", bytes.NewReader([]byte("sample workbook")))
	if err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	app := newTestHandlerApp(service)

	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/tasks/"+created.ID, nil))
	if err != nil {
		t.Fatalf("app.Test() get task error = %v", err)
	}
	var got Task
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		response.Body.Close()
		t.Fatalf("decode response task: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != fiber.StatusOK || got.ID != created.ID || got.UploadStatus != UploadCompleted || got.ProcessingStatus != StatusPending {
		t.Fatalf("status=%d task=%+v, want 200 and created task statuses", response.StatusCode, got)
	}

	response, err = app.Test(httptest.NewRequest(http.MethodGet, "/tasks/missing-task", nil))
	if err != nil {
		t.Fatalf("app.Test() missing task error = %v", err)
	}
	response.Body.Close()
	if response.StatusCode != fiber.StatusNotFound {
		t.Fatalf("missing task status = %d, want %d", response.StatusCode, fiber.StatusNotFound)
	}
}
