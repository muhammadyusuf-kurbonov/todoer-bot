# Project Rules

## NEVER delete or modify database files
- NEVER run `rm`, `DROP TABLE`, `DELETE FROM`, `TRUNCATE`, or any command that destroys data — not even temp/test/dev databases.
- This includes: `*.db`, `*.sqlite`, `*.sqlite3`, and any file matching `*db*` or `*sqlite*`.
- If you need a clean database for testing, create a new file with a unique name — never remove an existing one.
- When in doubt, ask before touching any file that could contain data.

# Repo Guide

## Structure
Single `package main` Go app (~800 loc). No internal packages.

| File | Role |
|------|------|
| `main.go` | Entry: bot init, polling loop, graceful shutdown |
| `handler.go` | Command dispatch (`/start`, `/add`, `/list`, `/done`, `/delete`, `/edit`, `/delay`) + callback queries |
| `db.go` | SQLite init (WAL mode), schema creation, Goose migration runner, CRUD |
| `reminder.go` | 10s ticker polling overdue tasks, send/update/delete reminder messages, in-memory active map |
| `tasks.go` | Task struct + helper |
| `timeparser.go` | Natural language → SQLite datetime (`"in 2h"`, `"tomorrow 10am"`) |
| `timeparser_test.go` | Only existing tests |
| `migrations/*.sql` | Goose v3 migrations |

## Build & run
```bash
CGO_ENABLED=0 go build -o todoer-bot .
TODOER_BOT_TOKEN=your:token TODOER_DB_PATH=tasks.db ./todoer-bot
```

Env vars (see `.env.example`): `TODOER_BOT_TOKEN`, `TODOER_DB_PATH`, optional `TODOER_MIGRATIONS_DIR`.

## Test
```bash
go test -v -run TestParseTime ./...
```

## Key facts
- **Pure-Go SQLite** (`modernc.org/sqlite`) — zero CGO, fully static binary. `CGO_ENABLED=0` is the norm.
- **Long-polling** (60s timeout), no webhook — no HTTPS/domain needed.
- **Graceful shutdown** via SIGINT/SIGTERM with `signal.NotifyContext` + `sync.WaitGroup`.
- **Goose migrations** run at startup from `migrations/` dir.
- **In-memory active reminder map** (`map[int64]activeReminder`) — lost on restart; next tick re-sends.
- **Multi-user** via `chat_id` on every query.
- **Docker**: multi-stage Alpine build, volume at `/data`.
