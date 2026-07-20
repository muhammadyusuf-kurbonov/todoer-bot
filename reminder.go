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
	rm.mu.Lock()
	existing, ok := rm.active[t.ID]
	if !ok {
		// Already stopped (e.g., user marked done between ticks)
		rm.mu.Unlock()
		return
	}

	rm.bot.deleteMessage(existing.ChatID, existing.MessageID)

	msgID, err := rm.bot.sendReminder(t.ChatID, t.ID, t.Title, t.DueAt)
	if err != nil {
		log.Printf("send reminder error for task %d: %v", t.ID, err)
		rm.mu.Unlock()
		return
	}

	rm.active[t.ID] = activeReminder{ChatID: t.ChatID, MessageID: msgID}
	rm.mu.Unlock()
}

func dbUpdateStatusToPending(db *sql.DB, id int64) {
	if _, err := db.Exec("UPDATE tasks SET status='pending', delay_until=NULL WHERE id=?", id); err != nil {
		log.Printf("failed to update task %d to pending: %v", id, err)
	}
}
