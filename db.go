package main

import (
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/pressly/goose/v3"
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
		delay_count INTEGER NOT NULL DEFAULT 0,
		created_at  TEXT NOT NULL DEFAULT (datetime('now'))
	);
	CREATE INDEX IF NOT EXISTS idx_tasks_due ON tasks(status, due_at);`

	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("create schema: %w", err)
	}

	migrationsDir := os.Getenv("TODOER_MIGRATIONS_DIR")
	if migrationsDir == "" {
		migrationsDir = "migrations"
	}
	if err := goose.SetDialect("sqlite3"); err != nil {
		return nil, fmt.Errorf("set dialect: %w", err)
	}
	if err := goose.Up(db, migrationsDir); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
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
		`SELECT id, chat_id, title, due_at, status, delay_until, delay_count, created_at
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
		if err := rows.Scan(&t.ID, &t.ChatID, &t.Title, &t.DueAt, &t.Status, &t.DelayUntil, &t.DelayCount, &t.CreatedAt); err != nil {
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
		`SELECT id, chat_id, title, due_at, status, delay_until, delay_count, created_at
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
		if err := rows.Scan(&t.ID, &t.ChatID, &t.Title, &t.DueAt, &t.Status, &t.DelayUntil, &t.DelayCount, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan overdue: %w", err)
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func delayTask(db *sql.DB, id, chatID int64, until string) error {
	_, err := db.Exec(
		"UPDATE tasks SET delay_count = delay_count + 1, status='delayed', delay_until=? WHERE id=? AND chat_id=?",
		until, id, chatID,
	)
	return err
}
