# Todoer Bot — Design Spec

## Overview

A minimal Telegram bot (Go + SQLite) that manages personal todo tasks and
reminds the user about overdue items with persistent notifications every 10
seconds. Deployed as a single Docker container.

---

## Architecture (shared across all versions)

```
┌──────────────────────────────────────────┐
│           todoer-bot (Go binary)           │
│                                            │
│  ┌──────────────────┐  ┌────────────────┐  │
│  │ Telegram Handler  │  │ Reminder Loop   │  │
│  │ (long polling)    │  │ (10s ticker)    │  │
│  │  - commands       │  │  - find overdue │  │
│  │  - inline buttons │  │  - delete old   │  │
│  │                   │  │  - send new msg │  │
│  │                   │  │  - update msg   │  │
│  │                   │  │  - inline btns  │  │
│  └────────┬──────────┘  └────────┬───────┘  │
│           │                      │           │
│           └──────────┬───────────┘           │
│                      ▼                      │
│           ┌────────────────────┐            │
│           │       SQLite       │            │
│           │    (tasks.db)      │            │
│           └────────────────────┘            │
└──────────────────────────────────────────┘
```

**Key decisions (all versions):**
- Single binary, single container — no external cron daemon
- Long polling (no webhook) — no HTTPS/domain needed
- Pure-Go SQLite (`modernc.org/sqlite`) — zero CGO, static binary
- Internal 10-second ticker drives reminder loop + overdue check in one
- In-memory map tracks `task_id → (chat_id, message_id)` for active reminders

## Database Schema

```sql
CREATE TABLE IF NOT EXISTS tasks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id     INTEGER NOT NULL,
    title       TEXT NOT NULL,
    due_at      TEXT NOT NULL DEFAULT (datetime('now')),
    status      TEXT NOT NULL DEFAULT 'pending'
                CHECK(status IN ('pending', 'delayed', 'done')),
    delay_until TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX idx_tasks_due ON tasks(status, due_at);
```

**Columns explained:**
- `due_at` — ISO-8601 timestamp. Defaults to NOW on insert.
  User can override with `in 2h`, `tomorrow 10am` etc.
- `status` — `pending` (waiting for reminder), `delayed` (snoozed),
  `done` (completed, filtered out).
- `delay_until` — when a delayed task should wake up. NULL for non-delayed.
- The index covers the common query: find tasks where status is pending
  and due_at ≤ now, OR status is delayed and delay_until ≤ now.

## Reminder Engine (shared)

The reminder loop runs in a goroutine with a **10-second ticker**. On each
tick it queries all tasks that need attention:

```sql
SELECT * FROM tasks WHERE
  (status = 'pending' AND due_at <= datetime('now')) OR
  (status = 'delayed'  AND delay_until <= datetime('now'));
```

For each returned task:

1. **No active reminder** → send a new reminder message with inline buttons.
   Store the `(task_id, chat_id, message_id)` in an in-memory map.
2. **Active reminder exists** → delete the old message (by stored message_id),
   send a new reminder message, update the map to the new message_id.
3. If task status is now `delayed` (user hit snooze after receiving the
   reminder) → clean up the in-memory entry, skip. Next tick will pick it
   up when `delay_until` expires.
4. If task status is `done` → remove from in-memory map, skip.

**Why in-memory map?** No need to persist current message IDs — if the bot
restarts, stale messages are harmless, and the next tick just sends fresh
ones.

## SQLite Concurrency

- `PRAGMA journal_mode=WAL;` on startup
- All DB access through a single `*sql.DB` (synchronous calls)
- Single writer (handler or reminder loop never write same row simultaneously)

## Project Structure

```
todoer-bot/
├── main.go           — entrypoint, bot setup, reminder loop
├── db.go             — SQLite queries
├── handler.go        — Telegram message handlers + inline button callbacks
├── reminder.go       — reminder loop logic (ticker, send/delete msgs)
├── timeparser.go     — natural language time parsing
├── go.mod
├── Dockerfile
└── .env.example
```

## Dockerfile (shared)

```dockerfile
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /todoer-bot .

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /todoer-bot /usr/local/bin/todoer-bot
VOLUME /data
ENV TODOER_DB_PATH=/data/tasks.db
CMD ["todoer-bot"]
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `TODOER_BOT_TOKEN` | — | Telegram bot token (required) |
| `TODOER_DB_PATH` | `tasks.db` | SQLite file path |

## Deployment

```bash
docker build -t todoer-bot .
docker run -d \
  -e TODOER_BOT_TOKEN="your:token" \
  -v todoer-data:/data \
  todoer-bot
```

---

## MVP (v1) — Minimal Task Management

**Goal:** Working bot that can add/list/done tasks and remind.

### Commands (v1)

| Command | Example | Description |
|---------|---------|-------------|
| `/start` | `/start` | Welcome message |
| `/add` | `/add Buy milk in 2h` | Create task. Defaults to NOW. |
| `/list` | `/list` | Show all non-done tasks (plain text). |
| `/done` | `/done 3` | Mark task complete by ID. |
| `/delete` | `/delete 3` | Remove task by ID. |
| `/edit` | `/edit 3 Buy milk tomorrow` | Change task title. Time in text is re-parsed. |

### Reminder message (v1)

```
⏰ Buy milk  (due 2h ago)
[✓ Done]  [⏰ 5 min]
```

- Both buttons appear on every reminder message
- `✓ Done` → marks task done, stops reminders
- `⏰ 5 min` → sets `delay_until = now + 5min`, stops current reminder cycle
- Reminder loop picks it up again after 5 minutes

### /list output (v1)

Plain numbered list, no interactivity:

```
📋 Your tasks:
1. Buy milk          🔴 (overdue 2h)
2. Call dentist      ⏳ (tomorrow 10am)
3. Write report      🔴 (due now)
```

---

## V2 — Interactive Task Management

**Goal:** Manage all tasks from a single interactive message — inline buttons
for every action, no need to type commands for common operations.

### Interactive /list (v2 overhaul)

`/list` now sends an **interactive message** with all non-done tasks and
inline buttons for each:

```
📋 Your Tasks (page 1/2):

1. 🔴 Buy milk        (overdue 2h)
   [✓] [⏰5m] [✗] [✏️]

2. ⏳ Call dentist    (tomorrow 10am)
   [✓] [✗] [✏️]

3. ✅ Sent report     (done 1h ago)
   [✗]

◀️  Page 1/2  ▶️
```

| Button | Action |
|--------|--------|
| `[✓]` | Mark task done, update message in-place |
| `[⏰5m]` | Delay 5 min, update message in-place |
| `[✗]` | Delete task, update message in-place |
| `[✏️]` | Prompt user to enter new title (via bot reply) |
| `◀️` `▶️` | Paginate (10 tasks per page) |

### /done button on reminder messages (v2)

Reminder messages also get the expanded button set:

```
⏰ Buy milk  (due 2h ago)
[✓ Done]  [⏰ 5 min]  [✗ Delete]  [✏️ Edit]
```

### Callback handling (v2)

All inline buttons use callback data like `action:taskId` (e.g. `done:3`,
`delay:3`, `delete:3`, `edit:3`).

- For `edit:N` — the bot answers the callback with a prompt: "Send the new
  title for task 3" → user types a plain message → bot receives it as a reply
  and updates the title.
- For all others — the bot updates the interactive /list message in-place
  (editMessageText with new keyboard) to reflect the change.

---

## Multi-User Support

Multi-user works out of the box — every query filters by `chat_id`.
Each Telegram user gets their own isolated task list. The chat_id is the
Telegram chat identifier sent with every update.

## Out of Scope (all versions)

- Web UI / dashboard
- Push notifications beyond Telegram
- Task categories / tags / priorities
- Recurring tasks
