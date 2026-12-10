package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

type Dispatcher interface{ TrySubmit(string) bool }

type FileStore interface {
	Save(path string, src io.Reader) error
}

type localFileStore struct{}

func (localFileStore) Save(path string, src io.Reader) error {
	tmp := path + ".uploading"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type Service struct {
	repo       *Repository
	dispatcher Dispatcher
	fileStore  FileStore
	uploadDir  string
}

func NewService(repo *Repository, dispatcher Dispatcher, uploadDir string) *Service {
	return NewServiceWithFileStore(repo, dispatcher, uploadDir, localFileStore{})
}

func NewServiceWithFileStore(repo *Repository, dispatcher Dispatcher, uploadDir string, fileStore FileStore) *Service {
	if fileStore == nil {
		fileStore = localFileStore{}
	}
	return &Service{repo: repo, dispatcher: dispatcher, fileStore: fileStore, uploadDir: uploadDir}
}

func (s *Service) Upload(ctx context.Context, sessionID, filename string, src io.Reader) (Task, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".xlsx" && ext != ".xls" {
		return Task{}, fiber.ErrBadRequest
	}
	if err := os.MkdirAll(s.uploadDir, 0750); err != nil {
		return Task{}, err
	}
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	_, err := s.repo.CreateReservedTask(ctx, id, sessionID)
	if err != nil {
		return Task{}, err
	}
	path := filepath.Join(s.uploadDir, id+ext)
	err = s.fileStore.Save(path, src)
	if err != nil {
		_ = os.Remove(path + ".uploading")
		_ = s.repo.FinishUpload(context.Background(), id, "", UploadFailed, StatusFailed)
		return Task{}, err
	}
	if !s.dispatcher.TrySubmit(id) {
		_ = os.Remove(path)
		_ = s.repo.FinishUpload(context.Background(), id, "", UploadFailed, StatusFailed)
		return Task{}, ErrQueueFull
	}
	finalizeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = s.repo.FinishUpload(finalizeCtx, id, path, UploadCompleted, StatusPending); err != nil {
		return Task{}, err
	}
	return s.repo.Get(ctx, id)
}

var ErrQueueFull = errors.New("task queue is full")

func (s *Service) Get(ctx context.Context, id string) (Task, error) { return s.repo.Get(ctx, id) }
