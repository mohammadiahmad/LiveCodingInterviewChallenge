# Task upload service

Go/Fiber service for asynchronous Excel uploads. Task and user metadata are
stored in SQLite; uploaded files are stored in the configured upload
directory. Worker count and queue capacity are also configurable.

From the project root, run `make run` (or `go run ./cmd/server`). The server
loads `config.json` from the current working directory. Set `CONFIG_FILE` to
load a different JSON config file. For example:

```json
{
  "server": { "address": ":3000" },
  "database": { "path": "./data/tasks.db" },
  "uploads": { "directory": "./uploads" },
  "worker": { "count": 4, "queue_capacity": 32 }
}
```

## Browser UI

Open `http://localhost:3000/`, enter `local-session` in the Session ID field,
and select an `.xls` or `.xlsx` file. The page shows the created task ID and
both statuses. Use the task lookup section to refresh a task later.

Users are provisioned by another process. The upload returns `401 Unauthorized`
if the session ID is missing or does not match a row in the `users` table. For
a fresh local database, start the server once to create the schema, then add a
test session:

```sql
INSERT INTO users(session_id, national_code, phone_number)
VALUES ('local-session', '0012345678', '+989120000000');
```

The session is checked in the SQLite database configured by `database.path`.
When using the default config, make sure the server is started from the project
root so it reads `./data/tasks.db`.

The API is also available directly: upload with `POST /tasks/upload`,
multipart field `file`, and header `X-Session-ID: local-session`. Retrieve
status with `GET /tasks/{id}`. Only `.xls` and `.xlsx` filenames are accepted;
parsing and business processing are intentionally stubbed out.
