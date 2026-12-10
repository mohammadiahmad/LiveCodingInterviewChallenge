# Azki Live Coding --- Excel Upload and Asynchronous Task Processing

## Context

The task is to design a small asynchronous Excel upload and processing
service using Go and Fiber.

The service accepts Excel files, creates one task per upload, stores
task metadata in a SQLite database, and processes accepted tasks
asynchronously through a bounded worker pool.

The exercise focuses on API design, concurrency safety, database state
management, background processing, and clear separation of
responsibilities. Excel parsing and business-specific processing are out
of scope.

## Go Code Style

- Follow the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md) for Go code conventions.
- Run `gofmt` on all Go source and test files.
- Keep imports in two groups: standard library, then all other packages.
- Group methods by receiver and keep exported functions ahead of private helpers where practical.
- Leave a blank line between top-level functions and declarations.

## Functional Requirements

### User context

-   User records are stored in a SQLite database.
-   Each user has a national code and a phone number.
-   Users are created by another process; user creation is not part of
    this exercise.

### File upload

-   A user can upload an Excel file through an HTTP API.
-   Each successful upload creates exactly one task.
-   The uploaded file is saved, and its file path is associated with the
    task.
-   The upload endpoint should return without waiting for background
    processing to finish.

### Session-level upload restriction

-   A session must not have more than one upload in progress at a time.
-   This restriction must hold when requests arrive concurrently,
    including requests from multiple browser tabs.
-   The check for an active upload and the creation/reservation of a new
    task must be atomic.

### Asynchronous task processing

-   After the file has been saved and the task has been accepted, the
    task is dispatched to a worker pool.
-   The number of workers is fixed and bounded.
-   The task queue has a fixed capacity.
-   Queue saturation must be handled explicitly through backpressure or
    a clear error response.

### Task status

-   Task state is stored in the SQLite-backed repository.
-   Clients can retrieve a task and inspect its current status.
-   Upload lifecycle and task-processing lifecycle are represented
    separately.

## Domain Concepts

### User

A user is identified by their national code and phone number. User
records already exist before this workflow begins.

### Task

A task represents the asynchronous processing request created for an
uploaded Excel file.

Task metadata includes: - Unique task ID. - Uploaded file path. - User
session identifier. - Task-processing status. - File-upload status.

### Status lifecycles

Upload status: - `in_progress` - `completed` - `failed`

Task status: - `pending` - `processing` - `completed` - `failed`

These are independent lifecycles. For example, an upload can be
completed while its task is still pending or processing.

## Architecture --- Vertical Slice

Organize the application by business capability and feature slice rather
than by technical layer across the entire application.

The primary vertical slice is **Task Upload and Processing**. It owns
the HTTP endpoints, application workflow, task persistence interactions,
and dispatch to background workers.

Suggested project structure:

``` text
myapp/
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── task/
│   │   ├── model.go
│   │   ├── repository.go
│   │   ├── service.go
│   │   ├── handler.go
│   │   └── routes.go
│   └── worker/
│       └── pool.go
└── go.mod
```

### Task feature slice

The task slice owns the end-to-end task use cases:

-   **HTTP handler:** receives upload and task-status requests,
    validates request-level input, and maps application results to HTTP
    responses.
-   **Application service:** coordinates the upload workflow, enforces
    use-case rules, creates tasks, saves files through an appropriate
    abstraction, and submits accepted tasks for processing.
-   **Repository:** stores and retrieves users and tasks in SQLite,
    and enforces atomic session-level upload reservation with a database
    transaction or equivalent constraint.
-   **Domain model:** defines task data and the independent upload and
    processing statuses.
-   **Routes:** registers the task endpoints with the Fiber application.

### Worker component

The worker component owns background execution:

-   Runs a fixed number of worker goroutines.
-   Reads task identifiers from a bounded queue.
-   Loads the current task state from the repository or through the
    task-processing boundary.
-   Updates task status as processing starts and finishes.
-   Marks the task completed or failed based on the processing result.

The queue is a dispatch mechanism, not the source of truth. Task state
remains in the repository. Queue messages should contain task
identifiers rather than mutable task objects.

### Application composition

The server entry point wires together the SQLite-backed repository, task
service, worker pool, Fiber handlers, and routes. It should not contain
business rules.

## Core Workflow

### Upload workflow

1.  Receive an Excel upload request.
2.  Resolve and validate the user's session.
3.  Check and reserve the session for an active upload atomically while
    creating the task.
4.  Save the uploaded file.
5.  Submit the task to the bounded worker queue.
6.  Mark the upload as completed once the file is saved and the task has
    been accepted for asynchronous processing.
7.  Return an accepted response containing the task identifier and
    current statuses.

If file saving fails, mark the upload as failed and release the session
reservation.

If the queue is full, do not claim that the task has been accepted.
Handle the failure explicitly and leave the task and upload statuses in
a consistent terminal or retryable state.

### Background processing workflow

1.  A worker receives a task identifier.
2.  The worker retrieves the task.
3.  The task status changes from pending to processing.
4.  The worker performs the processing operation.
5.  The task status changes to completed or failed.

Excel parsing and business logic are intentionally omitted from this
exercise.

### Task status retrieval

A client can request a task by ID and receive its metadata, upload
status, and processing status.

## API Contract

### Upload

-   Method: `POST`
-   Path: `/tasks/upload`
-   Content type: `multipart/form-data`
-   File field: `file`
-   Session identifier: supplied through the session/authentication
    context; `X-Session-ID` may be used for a simplified exercise.

Expected behavior: - `202 Accepted` when the file is saved and the task
is accepted for asynchronous processing. - `400 Bad Request` when the
request or file is invalid. - `401 Unauthorized` when the session is
missing or invalid. - `409 Conflict` when that session already has an
upload in progress. - `503 Service Unavailable` when the bounded queue
cannot accept the task, if using immediate rejection as the backpressure
policy.

### Get task

-   Method: `GET`
-   Path: `/tasks/{id}`

Expected behavior: - `200 OK` with the task and its current statuses. -
`404 Not Found` when the task does not exist.

## Concurrency and Consistency Requirements

-   Use SQLite transactions and appropriate constraints for concurrent
    state changes.
-   The active-upload check/reservation and task creation must happen
    atomically in one transaction.
-   Release the active-upload reservation when the upload succeeds or
    fails.
-   Do not hold repository locks during file I/O or task processing.
-   Return task values from repository methods so callers cannot mutate
    persisted state outside the repository.
-   Keep the worker count and queue capacity bounded.
-   Define queue-full behavior so accepted tasks cannot become stranded
    without an explicit state or recovery path.
-   Ensure shutdown closes the queue safely and allows workers to finish
    queued work.

## Key Design Decisions

-   **SQLite repository:** provides local persistence across process
    restarts while keeping the exercise self-contained. A single local
    SQLite database does not by itself provide multi-instance
    coordination if instances use separate database files.
-   **Worker pool:** limits concurrent processing and avoids creating an
    unbounded goroutine per request.
-   **Bounded queue:** limits memory growth and provides a clear
    backpressure boundary.
-   **Task ID in the queue:** keeps the repository as the source of
    truth and avoids stale task objects in the queue.
-   **Separate statuses:** upload completion and background processing
    completion are different events.
-   **Atomic session reservation:** prevents simultaneous uploads from
    the same session, including requests from separate tabs.
-   **Vertical-slice organization:** keeps the task use case and its
    business workflow together while allowing infrastructure components,
    such as the worker pool, to remain independently maintainable.

## Scope and Production Considerations

This implementation uses SQLite for persisted user and task metadata.
The in-memory worker queue is still process-local: queued work can be
lost if the process exits, and recovery of pending tasks is out of scope.
Multi-instance coordination depends on all instances sharing the same
SQLite database and its locking behavior; a distributed database or
coordination service may be needed at larger scale.

A production-grade implementation would additionally consider: -
A durable message broker or queue. - Retry
policies and idempotent task processing. - Recovery of tasks left in a
processing state. - Distributed coordination for session-level upload
restrictions across application instances. - Authentication and
authorization rather than trusting a client-supplied session header. -
File-size and file-type validation. - Observability through logs,
metrics, and tracing. - Graceful shutdown and operational health checks.

## Interview Topics to Be Ready to Discuss

-   Why use a worker pool instead of starting one goroutine per request?
-   Why should the queue be bounded?
-   What should happen when the queue is full?
-   Why should the queue carry task IDs rather than task objects?
-   How does the design prevent two tabs from uploading concurrently?
-   Why must session validation/reservation and task creation be atomic?
-   When should `Mutex` or `RWMutex` be used?
-   Why are upload status and task status separate?
-   Why does the upload endpoint return `202 Accepted`?
-   How should graceful shutdown work?
-   What happens if a worker panics or the process crashes?
-   How would retries, idempotency, and recovery be added?
-   How would session-level upload exclusivity work across multiple
    service instances?

## One-Sentence Summary

Build a Go and Fiber task-upload vertical slice that accepts Excel
files, stores task metadata in a SQLite-backed repository, prevents
concurrent uploads within the same session, and dispatches accepted
tasks to a bounded worker pool for asynchronous processing.
