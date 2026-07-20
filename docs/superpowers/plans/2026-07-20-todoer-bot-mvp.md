# Todoer Bot — MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A working Telegram bot that can add/list/done/delete/edit tasks and remind the user about overdue tasks with 10-second notifications.

**Architecture:** Single Go binary with internal 10-second ticker driving the reminder loop. SQLite for persistence (pure-Go driver, no CGO). Long-polling Telegram API.

**Tech Stack:** Go 1.22+, `modernc.org/sqlite`, `go-telegram-bot-api/v5`, Alpine Docker

---

## Global Constraints

- Pure-Go SQLite (`modernc.org/sqlite`) — zero CGO, static binary
- Single Docker container, single binary — no external cron daemon
- All queries filter by `chat_id` for multi-user isolation
- In-memory map tracks `task_id → (chat_id, message_id)` for active reminders
- `PRAGMA journal_mode=WAL` on DB startup

---

## File Structure

```
todoer-bot/
├── main.go             — entrypoint, bot polling loop, graceful shutdown
├── db.go               — SQLite init + CRUD queries
├── handler.go          — Telegram message/command/callback dispatchers
├── reminder.go         — 10-second reminder ticker + message management
├── timeparser.go       — natural language time parsing ("in 2h", "tomorrow")
├── tasks.go            — Task struct + shared types
├── go.mod / go.sum
├── Dockerfile
└── .env.example
```

## Interfaces (cross-task contract)

```go
// tasks.go — shared types
type Task struct {
    ID          int64   `json:"id"`
    ChatID      int64   `json:"chat_id"`
    Title       string  `json:"title"`
    DueAt       string  `json:"due_at"`       // ISO8601
    Status      string  `json:"status"`        // pending | delayed | done
    DelayUntil  *string `json:"delay_until"`  // nullable ISO8601
    CreatedAt   string  `json:"created_at"`
}

// db.go — all functions take *sql.DB (opened in main.go)
func initDB(path string) (*sql.DB, error)
func addTask(db *sql.DB, chatID int64, title, dueAt string) (int64, error)
func listTasks(db *sql.DB, chatID int64) ([]Task, error)
func doneTask(db *sql.DB, id, chatID int64) error
func deleteTask(db *sql.DB, id, chatID int64) error
func editTask(db *sql.DB, id, chatID int64, title, dueAt string) error
func getOverdueTasks(db *sql.DB) ([]Task, error)
func delayTask(db *sql.DB, id int64, until string) error

// timeparser.go
func parseTime(input string) string  // returns ISO8601 string or empty on fail

// handler.go — Bot struct has api + db
type Bot struct {
    api *tgbotapi.BotAPI
    db  *sql.DB
    rm  *ReminderManager
}
func NewBot(api *tgbotapi.BotAPI, db *sql.DB) *Bot
func (b *Bot) HandleUpdate(update tgbotapi.Update)

// reminder.go
type ReminderManager struct { ... }
func NewReminderManager(api *tgbotapi.BotAPI, db *sql.DB) *ReminderManager
func (rm *ReminderManager) Start(ctx context.Context)
func (rm *ReminderManager) StopReminder(taskID int64)
```

---

### Task 1: Project scaffold + dependencies

**Files:**
- Create: `go.mod`
- Create: `tasks.go`
- Create: `main.go` (skeleton with bot init + polling loop)

- [ ] **Step 1: Initialize module**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go mod init todoer-bot
```

- [ ] **Step 2: Create tasks.go with shared types**

```go
package main

import "time"

type Task struct {
    ID         int64   `json:"id"`
    ChatID     int64   `json:"chat_id"`
    Title      string  `json:"title"`
    DueAt      string  `json:"due_at"`
    Status     string  `json:"status"`
    DelayUntil *string `json:"delay_until"`
    CreatedAt  string  `json:"created_at"`
}

func overdueSince(dueAt string) string {
    t, err := time.Parse("2006-01-02 15:04:05", dueAt)
    if err != nil {
        return ""
    }
    d := time.Since(t)
    h := int(d.Hours())
    m := int(d.Minutes()) % 60
    if h > 0 {
        return fmt.Sprintf("%dh %dm ago", h, m)
    }
    return fmt.Sprintf("%dm ago", m)
}
```

Wait — this uses `fmt` but I haven't imported it. Let me fix:

```go
package main

import (
    "fmt"
    "time"
)

type Task struct {
    ID         int64   `json:"id"`
    ChatID     int64   `json:"chat_id"`
    Title      string  `json:"title"`
    DueAt      string  `json:"due_at"`      // "2006-01-02 15:04:05"
    Status     string  `json:"status"`       // pending | delayed | done
    DelayUntil *string `json:"delay_until"` // nullable
    CreatedAt  string  `json:"created_at"`
}

func overdueSince(dueAt string) string {
    t, err := time.Parse("2006-01-02 15:04:05", dueAt)
    if err != nil {
        return ""
    }
    d := time.Since(t)
    h := int(d.Hours())
    m := int(d.Minutes()) % 60
    if h > 0 {
        return fmt.Sprintf("%dh %dm ago", h, m)
    }
    return fmt.Sprintf("%dm ago", m)
}
```

- [ ] **Step 3: Create main.go skeleton**

```go
package main

import (
    "log"
    "os"
    "os/signal"
    "syscall"

    tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func main() {
    token := os.Getenv("TODOER_BOT_TOKEN")
    if token == "" {
        log.Fatal("TODOER_BOT_TOKEN is required")
    }

    api, err := tgbotapi.NewBotAPI(token)
    if err != nil {
        log.Fatalf("failed to create bot: %v", err)
    }
    log.Printf("authorized as @%s", api.Self.UserName)

    dbPath := os.Getenv("TODOER_DB_PATH")
    if dbPath == "" {
        dbPath = "tasks.db"
    }

    db, err := initDB(dbPath)
    if err != nil {
        log.Fatalf("failed to init db: %v", err)
    }
    defer db.Close()

    bot := NewBot(api, db)

    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    go bot.rm.Start(ctx)

    u := tgbotapi.NewUpdate(0)
    u.Timeout = 60

    for {
        select {
        case <-ctx.Done():
            log.Println("shutting down...")
            return
        default:
        }

        updates := api.GetUpdatesChan(u)
        for update := range updates {
            bot.HandleUpdate(update)
        }
    }
}
```

- [ ] **Step 4: Install dependencies**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go get github.com/go-telegram-bot-api/telegram-bot-api/v5
go get modernc.org/sqlite
go mod tidy
```

- [ ] **Step 5: Verify it compiles**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go build ./...
```
Expected: compilation succeeds (even though `initDB`, `NewBot` etc. are not yet defined — the skeleton will reference them but we haven't written them yet, so it will fail. That's fine for now.)

Actually, I realize the skeleton references `initDB`, `NewBot`, `bot.rm.Start` which don't exist yet. So it won't compile yet. Let me note that.

---

### Task 2: Database layer

**Files:**
- Create: `db.go`

- [ ] **Step 1: Write db.go with full CRUD**

```go
package main

import (
    "database/sql"
    "fmt"
    "time"

    _ "modernc.org/sqlite"
)

func initDB(path string) (*sql.DB, error) {
    db, err := sql.Open("sqlite", path)
    if err != nil {
        return nil, fmt.Errorf("open db: %w", err)
    }

    if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
        return nil, fmt.Errorf("enable wal: %w", err)
    }

    schema := `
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
    CREATE INDEX IF NOT EXISTS idx_tasks_due ON tasks(status, due_at);`

    if _, err := db.Exec(schema); err != nil {
        return nil, fmt.Errorf("create schema: %w", err)
    }

    return db, nil
}

func addTask(db *sql.DB, chatID int64, title, dueAt string) (int64, error) {
    if dueAt == "" {
        dueAt = time.Now().UTC().Format("2006-01-02 15:04:05")
    }
    res, err := db.Exec(
        "INSERT INTO tasks (chat_id, title, due_at) VALUES (?, ?, ?)",
        chatID, title, dueAt,
    )
    if err != nil {
        return 0, fmt.Errorf("add task: %w", err)
    }
    return res.LastInsertId()
}

func listTasks(db *sql.DB, chatID int64) ([]Task, error) {
    rows, err := db.Query(
        `SELECT id, chat_id, title, due_at, status, delay_until, created_at
         FROM tasks WHERE chat_id = ? AND status != 'done'
         ORDER BY due_at ASC`, chatID,
    )
    if err != nil {
        return nil, fmt.Errorf("list tasks: %w", err)
    }
    defer rows.Close()

    var tasks []Task
    for rows.Next() {
        var t Task
        if err := rows.Scan(&t.ID, &t.ChatID, &t.Title, &t.DueAt, &t.Status, &t.DelayUntil, &t.CreatedAt); err != nil {
            return nil, fmt.Errorf("scan task: %w", err)
        }
        tasks = append(tasks, t)
    }
    return tasks, rows.Err()
}

func doneTask(db *sql.DB, id, chatID int64) error {
    res, err := db.Exec("UPDATE tasks SET status='done' WHERE id=? AND chat_id=?", id, chatID)
    if err != nil {
        return fmt.Errorf("done task: %w", err)
    }
    n, _ := res.RowsAffected()
    if n == 0 {
        return fmt.Errorf("task %d not found", id)
    }
    return nil
}

func deleteTask(db *sql.DB, id, chatID int64) error {
    res, err := db.Exec("DELETE FROM tasks WHERE id=? AND chat_id=?", id, chatID)
    if err != nil {
        return fmt.Errorf("delete task: %w", err)
    }
    n, _ := res.RowsAffected()
    if n == 0 {
        return fmt.Errorf("task %d not found", id)
    }
    return nil
}

func editTask(db *sql.DB, id, chatID int64, title, dueAt string) error {
    if dueAt == "" {
        _, err := db.Exec("UPDATE tasks SET title=? WHERE id=? AND chat_id=?", title, id, chatID)
        return err
    }
    _, err := db.Exec("UPDATE tasks SET title=?, due_at=? WHERE id=? AND chat_id=?", title, dueAt, id, chatID)
    return err
}

func getOverdueTasks(db *sql.DB) ([]Task, error) {
    rows, err := db.Query(
        `SELECT id, chat_id, title, due_at, status, delay_until, created_at
         FROM tasks WHERE
           (status = 'pending' AND due_at <= datetime('now')) OR
           (status = 'delayed'  AND delay_until <= datetime('now'))`,
    )
    if err != nil {
        return nil, fmt.Errorf("get overdue: %w", err)
    }
    defer rows.Close()

    var tasks []Task
    for rows.Next() {
        var t Task
        if err := rows.Scan(&t.ID, &t.ChatID, &t.Title, &t.DueAt, &t.Status, &t.DelayUntil, &t.CreatedAt); err != nil {
            return nil, fmt.Errorf("scan overdue: %w", err)
        }
        tasks = append(tasks, t)
    }
    return tasks, rows.Err()
}

func delayTask(db *sql.DB, id int64, until string) error {
    _, err := db.Exec(
        "UPDATE tasks SET status='delayed', delay_until=? WHERE id=?",
        until, id,
    )
    return err
}
```

- [ ] **Step 2: Verify db.go compiles**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go build ./...
```
Expected: still won't fully compile (missing handler/reminder) but `db.go` itself is syntactically valid.

---

### Task 3: Time parser

**Files:**
- Create: `timeparser.go`
- Create: `timeparser_test.go`

- [ ] **Step 1: Write the time parser**

```go
package main

import (
    "regexp"
    "strconv"
    "strings"
    "time"
)

// parseTime parses a human-readable relative time expression and returns
// an ISO8601 SQLite datetime string. Returns empty string on failure.
func parseTime(input string) string {
    input = strings.TrimSpace(strings.ToLower(input))
    if input == "" || input == "now" {
        return time.Now().UTC().Format("2006-01-02 15:04:05")
    }

    // "in 2h", "in 30m", "in 1h30m"
    re := regexp.MustCompile(`^in\s+(?:(\d+)h)?\s*(?:(\d+)m)?$`)
    if m := re.FindStringSubmatch(input); m != nil {
        now := time.Now().UTC()
        if h := m[1]; h != "" {
            n, _ := strconv.Atoi(h)
            now = now.Add(time.Duration(n) * time.Hour)
        }
        if min := m[2]; min != "" {
            n, _ := strconv.Atoi(min)
            now = now.Add(time.Duration(n) * time.Minute)
        }
        return now.Format("2006-01-02 15:04:05")
    }

    // "tomorrow 10am", "tomorrow 10:30"
    re2 := regexp.MustCompile(`^tomorrow\s*(?:(\d+)(?::(\d+))?\s*(am|pm)?)?$`)
    if m := re2.FindStringSubmatch(input); m != nil {
        now := time.Now().UTC()
        tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
        if m[1] != "" {
            h, _ := strconv.Atoi(m[1])
            min := 0
            if m[2] != "" {
                min, _ = strconv.Atoi(m[2])
            }
            if m[3] == "pm" && h < 12 {
                h += 12
            }
            if m[3] == "am" && h == 12 {
                h = 0
            }
            tomorrow = time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), h, min, 0, 0, time.UTC)
        }
        return tomorrow.Format("2006-01-02 15:04:05")
    }

    return ""
}
```

- [ ] **Step 2: Write the tests**

```go
package main

import (
    "strings"
    "testing"
    "time"
)

func TestParseTime_Now(t *testing.T) {
    got := parseTime("")
    if got == "" {
        t.Fatal("expected non-empty time for empty input")
    }
    // Should return current time in UTC
    _, err := time.Parse("2006-01-02 15:04:05", got)
    if err != nil {
        t.Fatalf("invalid time format: %v", err)
    }
}

func TestParseTime_NowExplicit(t *testing.T) {
    got := parseTime("now")
    if got == "" {
        t.Fatal("expected non-empty time for 'now'")
    }
}

func TestParseTime_InHours(t *testing.T) {
    before := time.Now().UTC()
    got := parseTime("in 2h")
    after := time.Now().UTC().Add(2 * time.Hour).Add(time.Second)

    parsed, err := time.Parse("2006-01-02 15:04:05", got)
    if err != nil {
        t.Fatalf("invalid time format: %v", err)
    }

    if parsed.Before(before.Add(2*time.Hour-time.Minute)) || parsed.After(after) {
        t.Errorf("in 2h should be ~2h from now, got %v", parsed)
    }
}

func TestParseTime_InMinutes(t *testing.T) {
    got := parseTime("in 30m")
    if got == "" {
        t.Fatal("expected non-empty time for 'in 30m'")
    }
}

func TestParseTime_InHoursAndMinutes(t *testing.T) {
    got := parseTime("in 1h30m")
    if got == "" {
        t.Fatal("expected non-empty time for 'in 1h30m'")
    }
}

func TestParseTime_TomorrowNoTime(t *testing.T) {
    got := parseTime("tomorrow")
    if got == "" {
        t.Fatal("expected non-empty time for 'tomorrow'")
    }
    // Should be tomorrow at midnight UTC
    parts := strings.Split(got, " ")
    if len(parts) != 2 {
        t.Fatalf("expected 'date time' format, got %s", got)
    }
    if parts[1] != "00:00:00" {
        t.Errorf("expected midnight for 'tomorrow', got %s", parts[1])
    }
}

func TestParseTime_TomorrowAtTime(t *testing.T) {
    got := parseTime("tomorrow 10am")
    if got == "" {
        t.Fatal("expected non-empty time for 'tomorrow 10am'")
    }
    if !strings.HasSuffix(got, "10:00:00") {
        t.Errorf("expected 10:00:00, got %s", got)
    }
}

func TestParseTime_Invalid(t *testing.T) {
    got := parseTime("next never")
    if got != "" {
        t.Errorf("expected empty for invalid input, got %s", got)
    }
}
```

- [ ] **Step 3: Run the tests**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go test -v -run TestParseTime
```
Expected: all tests PASS.

- [ ] **Step 4: Commit**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
git add go.mod go.sum tasks.go main.go db.go timeparser.go timeparser_test.go
git commit -m "feat: project scaffold + db + time parser"
```

---

### Task 4: Command handlers

**Files:**
- Create: `handler.go`

- [ ] **Step 1: Write handler.go**

```go
package main

import (
    "fmt"
    "log"
    "strconv"
    "strings"
    "time"

    tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Bot struct {
    api *tgbotapi.BotAPI
    db  *sql.DB
    rm  *ReminderManager
}

func NewBot(api *tgbotapi.BotAPI, db *sql.DB) *Bot {
    b := &Bot{api: api, db: db}
    b.rm = NewReminderManager(api, db, b)
    return b
}

func (b *Bot) HandleUpdate(update tgbotapi.Update) {
    if update.Message != nil {
        b.handleMessage(update.Message)
        return
    }
    if update.CallbackQuery != nil {
        b.handleCallback(update.CallbackQuery)
    }
}

func (b *Bot) handleMessage(msg *tgbotapi.Message) {
    if !msg.IsCommand() {
        return
    }

    switch msg.Command() {
    case "start":
        b.handleStart(msg)
    case "add":
        b.handleAdd(msg)
    case "list":
        b.handleList(msg)
    case "done":
        b.handleDone(msg)
    case "delete":
        b.handleDelete(msg)
    case "edit":
        b.handleEdit(msg)
    }
}

func (b *Bot) handleStart(msg *tgbotapi.Message) {
    text := "Hello! I'm your todo bot.\n\n" +
        "Commands:\n" +
        "/add Buy milk in 2h — add task (default: now)\n" +
        "/list — show pending tasks\n" +
        "/done 3 — mark task 3 complete\n" +
        "/delete 3 — delete task 3\n" +
        "/edit 3 New title — edit task 3"
    b.sendText(msg.Chat.ID, text)
}

func (b *Bot) handleAdd(msg *tgbotapi.Message) {
    args := strings.TrimSpace(msg.CommandArguments())
    if args == "" {
        b.sendText(msg.Chat.ID, "Usage: /add Buy milk in 2h")
        return
    }

    title, dueAt := parseTitleAndTime(args)
    id, err := addTask(b.db, msg.Chat.ID, title, dueAt)
    if err != nil {
        log.Printf("add error: %v", err)
        b.sendText(msg.Chat.ID, "Failed to add task.")
        return
    }
    b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d added: %s", id, title))
}

func (b *Bot) handleList(msg *tgbotapi.Message) {
    tasks, err := listTasks(b.db, msg.Chat.ID)
    if err != nil {
        log.Printf("list error: %v", err)
        b.sendText(msg.Chat.ID, "Failed to list tasks.")
        return
    }

    if len(tasks) == 0 {
        b.sendText(msg.Chat.ID, "No pending tasks. Add one with /add")
        return
    }

    var sb strings.Builder
    sb.WriteString("📋 Your tasks:\n")
    for i, t := range tasks {
        status := ""
        if t.Status == "delayed" {
            status = " ⏳ (snoozed)"
        } else if t.DueAt <= time.Now().UTC().Format("2006-01-02 15:04:05") {
            status = fmt.Sprintf(" 🔴 (overdue %s)", overdueSince(t.DueAt))
        } else {
            status = fmt.Sprintf(" ⏰ (%s)", formatFutureTime(t.DueAt))
        }
        sb.WriteString(fmt.Sprintf("%d. %s%s\n", i+1, t.Title, status))
    }

    b.sendText(msg.Chat.ID, sb.String())
}

func (b *Bot) handleDone(msg *tgbotapi.Message) {
    id, err := parseID(msg.CommandArguments())
    if err != nil {
        b.sendText(msg.Chat.ID, "Usage: /done 3")
        return
    }
    if err := doneTask(b.db, id, msg.Chat.ID); err != nil {
        b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
        return
    }
    b.rm.StopReminder(id)
    b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d marked done.", id))
}

func (b *Bot) handleDelete(msg *tgbotapi.Message) {
    id, err := parseID(msg.CommandArguments())
    if err != nil {
        b.sendText(msg.Chat.ID, "Usage: /delete 3")
        return
    }
    if err := deleteTask(b.db, id, msg.Chat.ID); err != nil {
        b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
        return
    }
    b.rm.StopReminder(id)
    b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d deleted.", id))
}

func (b *Bot) handleEdit(msg *tgbotapi.Message) {
    args := strings.TrimSpace(msg.CommandArguments())
    parts := strings.SplitN(args, " ", 2)
    if len(parts) < 2 {
        b.sendText(msg.Chat.ID, "Usage: /edit 3 New title")
        return
    }
    id, err := strconv.ParseInt(parts[0], 10, 64)
    if err != nil {
        b.sendText(msg.Chat.ID, "Usage: /edit 3 New title")
        return
    }
    title, dueAt := parseTitleAndTime(parts[1])
    if err := editTask(b.db, id, msg.Chat.ID, title, dueAt); err != nil {
        b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
        return
    }
    b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d updated.", id))
}

func (b *Bot) handleCallback(query *tgbotapi.CallbackQuery) {
    parts := strings.SplitN(query.Data, ":", 2)
    if len(parts) != 2 {
        return
    }
    action := parts[0]
    taskID, err := strconv.ParseInt(parts[1], 10, 64)
    if err != nil {
        return
    }

    switch action {
    case "done":
        if err := doneTask(b.db, taskID, query.Message.Chat.ID); err != nil {
            b.answerCallback(query.ID, "Task not found")
            return
        }
        b.rm.StopReminder(taskID)
        b.answerCallback(query.ID, "Task done!")
        b.deleteMessage(query.Message.Chat.ID, query.Message.MessageID)

    case "delay":
        until := time.Now().UTC().Add(5 * time.Minute).Format("2006-01-02 15:04:05")
        if err := delayTask(b.db, taskID, until); err != nil {
            b.answerCallback(query.ID, "Error")
            return
        }
        b.rm.StopReminder(taskID)
        b.answerCallback(query.ID, "Snoozed 5 min")
        b.deleteMessage(query.Message.Chat.ID, query.Message.MessageID)
    }
}

// --- helpers ---

func (b *Bot) sendText(chatID int64, text string) {
    msg := tgbotapi.NewMessage(chatID, text)
    if _, err := b.api.Send(msg); err != nil {
        log.Printf("send error: %v", err)
    }
}

func (b *Bot) sendReminder(chatID int64, taskID int64, title, dueAt string) (int, error) {
    text := fmt.Sprintf("⏰ %s (due %s)", title, overdueSince(dueAt))
    keyboard := tgbotapi.NewInlineKeyboardMarkup(
        tgbotapi.NewInlineKeyboardRow(
            tgbotapi.NewInlineKeyboardButtonData("✓ Done", fmt.Sprintf("done:%d", taskID)),
            tgbotapi.NewInlineKeyboardButtonData("⏰ 5 min", fmt.Sprintf("delay:%d", taskID)),
        ),
    )
    msg := tgbotapi.NewMessage(chatID, text)
    msg.ReplyMarkup = &keyboard
    sent, err := b.api.Send(msg)
    if err != nil {
        return 0, err
    }
    return sent.MessageID, nil
}

func (b *Bot) deleteMessage(chatID int64, msgID int) {
    del := tgbotapi.NewDeleteMessage(chatID, msgID)
    if _, err := b.api.Request(del); err != nil {
        log.Printf("delete error: %v", err)
    }
}

func (b *Bot) answerCallback(id, text string) {
    cb := tgbotapi.NewCallback(id, text)
    if _, err := b.api.Request(cb); err != nil {
        log.Printf("callback answer error: %v", err)
    }
}

// parseTitleAndTime splits "Buy milk in 2h" into ("Buy milk", "2024-01-01 14:00:00")
func parseTitleAndTime(input string) (string, string) {
    // Try to find time expression at end: "in 2h", "in 30m", "tomorrow", "tomorrow 10am"
    lower := strings.ToLower(input)

    patterns := []struct {
        prefix string
        fn     func(string) string
    }{
        {" in ", func(s string) string { idx := strings.LastIndex(lower, " in "); return parseTime(s[idx+1:]) }},
        {" tomorrow", func(s string) string { idx := strings.LastIndex(lower, " tomorrow"); return parseTime(s[idx+1:]) }},
        {" now", func(s string) string { return parseTime("now") }},
    }

    for _, p := range patterns {
        if idx := strings.LastIndex(lower, p.prefix); idx >= 0 {
            if dueAt := p.fn(input); dueAt != "" {
                title := strings.TrimSpace(input[:idx])
                if title == "" {
                    continue
                }
                return title, dueAt
            }
        }
    }

    return input, parseTime("now")
}

func parseID(s string) (int64, error) {
    return strconv.ParseInt(strings.TrimSpace(s), 10, 64)
}

func formatFutureTime(dueAt string) string {
    t, err := time.Parse("2006-01-02 15:04:05", dueAt)
    if err != nil {
        return dueAt
    }
    d := time.Until(t)
    h := int(d.Hours())
    m := int(d.Minutes()) % 60
    if h > 0 {
        return fmt.Sprintf("in %dh %dm", h, m)
    }
    return fmt.Sprintf("in %dm", m)
}
```

---

### Task 5: Reminder engine

**Files:**
- Create: `reminder.go`

- [ ] **Step 1: Write reminder.go**

```go
package main

import (
    "context"
    "database/sql"
    "log"
    "sync"
    "time"

    tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type activeReminder struct {
    ChatID    int64
    MessageID int
}

type ReminderManager struct {
    api    *tgbotapi.BotAPI
    db     *sql.DB
    bot    *Bot
    active map[int64]activeReminder // taskID → reminder state
    mu     sync.RWMutex
}

func NewReminderManager(api *tgbotapi.BotAPI, db *sql.DB, bot *Bot) *ReminderManager {
    return &ReminderManager{
        api:    api,
        db:     db,
        bot:    bot,
        active: make(map[int64]activeReminder),
    }
}

func (rm *ReminderManager) Start(ctx context.Context) {
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            rm.runTick()
        }
    }
}

func (rm *ReminderManager) StopReminder(taskID int64) {
    rm.mu.Lock()
    defer rm.mu.Unlock()
    delete(rm.active, taskID)
}

func (rm *ReminderManager) runTick() {
    tasks, err := getOverdueTasks(rm.db)
    if err != nil {
        log.Printf("reminder tick error: %v", err)
        return
    }

    for _, t := range tasks {
        // If task was delayed, switch it back to pending so next tick picks it up
        if t.Status == "delayed" {
            dbUpdateStatusToPending(rm.db, t.ID)
        }
        rm.sendOrUpdateReminder(t)
    }
}

func (rm *ReminderManager) sendOrUpdateReminder(t Task) {
    rm.mu.RLock()
    existing, ok := rm.active[t.ID]
    rm.mu.RUnlock()

    if ok {
        // Delete old message, send new one (triggers notification)
        rm.bot.deleteMessage(existing.ChatID, existing.MessageID)
    }

    msgID, err := rm.bot.sendReminder(t.ChatID, t.ID, t.Title, t.DueAt)
    if err != nil {
        log.Printf("send reminder error for task %d: %v", t.ID, err)
        return
    }

    rm.mu.Lock()
    rm.active[t.ID] = activeReminder{ChatID: t.ChatID, MessageID: msgID}
    rm.mu.Unlock()
}

func dbUpdateStatusToPending(db *sql.DB, id int64) {
    _, _ = db.Exec("UPDATE tasks SET status='pending', delay_until=NULL WHERE id=?", id)
}
```

- [ ] **Step 2: Verify it all compiles**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go build ./...
```
Expected: successful compilation (all symbols resolved now). If errors, fix them.

---

### Task 6: Dockerfile, env example, and finalize

**Files:**
- Create: `Dockerfile`
- Create: `.env.example`
- Modify: `main.go` (polish)

- [ ] **Step 1: Create Dockerfile**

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

- [ ] **Step 2: Create .env.example**

```
TODOER_BOT_TOKEN=your:telegram_bot_token_here
TODOER_DB_PATH=tasks.db
```

- [ ] **Step 3: Update main.go — add missing context import (check the skeleton)**

Make sure `main.go` imports `"context"` (it should already be in the skeleton).

- [ ] **Step 4: Final build check**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
go vet ./...
go build -o todoer-bot .
```
Expected: clean vet, clean build.

- [ ] **Step 5: Docker build check**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
docker build -t todoer-bot .
```
Expected: build succeeds with no errors.

- [ ] **Step 6: Commit**

```bash
cd /home/muhammadyusuf-kurbonov/Projects/MyProjects/todoer-bot
git add Dockerfile .env.example handler.go reminder.go
git commit -m "feat: command handlers, reminder engine, Dockerfile"
```

---

## V2 Plan (future, not yet implemented)

When ready, the V2 interactive list and enhanced reminders will be added as:

- **Task 7**: Interactive /list with per-task inline buttons + pagination
- **Task 8**: Enhanced reminder messages with full button set (✓, ⏰5m, ✗, ✏️)
- **Task 9**: Edit flow via callback → inline prompt → reply capture
