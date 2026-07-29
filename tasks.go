package main

import (
	"fmt"
	"time"
)

type Task struct {
	ID         int64   `json:"id"`
	ChatID     int64   `json:"chat_id"`
	Title      string  `json:"title"`
	DueAt      string  `json:"due_at"`       // "2006-01-02 15:04:05"
	Status     string  `json:"status"`       // pending | delayed | done
	DelayUntil *string `json:"delay_until"`  // nullable
	DelayCount int     `json:"delay_count"`
	CreatedAt  string  `json:"created_at"`
}

// overdueSince returns a human-readable string describing how long ago
// the given dueAt timestamp was. Returns "" if the timestamp can't be parsed.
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
