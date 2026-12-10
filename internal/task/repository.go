package task

import (
	"context"
	"database/sql"
	"errors"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound       = errors.New("task not found")
	ErrUploadInFlight = errors.New("session already has an upload or task in progress")
	ErrInvalidSession = errors.New("session is not associated with a user")
)

type Repository struct{ db *sql.DB }

func OpenRepository(ctx context.Context, dsn string) (*Repository, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.ExecContext(ctx, `PRAGMA busy_timeout = 5000`); err != nil {
		db.Close()
		return nil, err
	}
	const schema = `
CREATE TABLE IF NOT EXISTS users (
  session_id TEXT PRIMARY KEY,
  national_code TEXT NOT NULL UNIQUE,
  phone_number TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS tasks (
  id TEXT PRIMARY KEY,
  file_path TEXT NOT NULL DEFAULT '',
  session_id TEXT NOT NULL,
  upload_status TEXT NOT NULL,
  processing_status TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS active_uploads (
  session_id TEXT PRIMARY KEY REFERENCES users(session_id),
  task_id TEXT NOT NULL UNIQUE REFERENCES tasks(id)
);`
	if _, err = db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Repository{db: db}, nil
}

func (r *Repository) Close() error { return r.db.Close() }

// CreateReservedTask validates the pre-existing session and atomically reserves it while creating a task.
func (r *Repository) CreateReservedTask(ctx context.Context, id, sessionID string) (Task, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE session_id = ?`, sessionID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrInvalidSession
	} else if err != nil {
		return Task{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM tasks
		WHERE session_id = ? AND processing_status IN (?, ?)
		LIMIT 1`, sessionID, StatusPending, StatusProcessing).Scan(&exists)
	if err == nil {
		return Task{}, ErrUploadInFlight
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Task{}, err
	}
	now := time.Now().UTC()
	t := Task{ID: id, SessionID: sessionID, UploadStatus: UploadInProgress, ProcessingStatus: StatusPending, CreatedAt: now, UpdatedAt: now}
	_, err = tx.ExecContext(ctx, `INSERT INTO tasks(id,file_path,session_id,upload_status,processing_status,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, t.ID, t.FilePath, t.SessionID, t.UploadStatus, t.ProcessingStatus, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return Task{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO active_uploads(session_id,task_id) VALUES(?,?)`, sessionID, id); err != nil {
		var active int
		if qerr := tx.QueryRowContext(ctx, `SELECT 1 FROM active_uploads WHERE session_id=?`, sessionID).Scan(&active); qerr == nil {
			return Task{}, ErrUploadInFlight
		}
		return Task{}, err
	}
	if err = tx.Commit(); err != nil {
		return Task{}, err
	}
	return t, nil
}

func (r *Repository) FinishUpload(ctx context.Context, id, path string, status UploadStatus, taskStatus ProcessingStatus) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `UPDATE tasks SET file_path=?,upload_status=?,processing_status=CASE WHEN ?=? THEN ? ELSE processing_status END,updated_at=? WHERE id=?`, path, status, status, UploadFailed, taskStatus, now, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if status == UploadFailed {
		if _, err = tx.ExecContext(ctx, `DELETE FROM active_uploads WHERE task_id=?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repository) UpdateProcessingStatus(ctx context.Context, id string, status ProcessingStatus) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE tasks SET processing_status=?,updated_at=? WHERE id=?`, status, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if status == StatusCompleted || status == StatusFailed {
		if _, err = tx.ExecContext(ctx, `DELETE FROM active_uploads WHERE task_id=?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repository) Get(ctx context.Context, id string) (Task, error) {
	var t Task
	var created, updated string
	err := r.db.QueryRowContext(ctx, `SELECT id,file_path,session_id,upload_status,processing_status,created_at,updated_at FROM tasks WHERE id=?`, id).Scan(&t.ID, &t.FilePath, &t.SessionID, &t.UploadStatus, &t.ProcessingStatus, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	t.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return Task{}, err
	}
	t.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return t, err
}
