package main

import (
	"database/sql"
	"fmt"
	"log"
	"regexp"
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
		b.handleDelayReply(msg)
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
	case "delay":
		b.handleDelay(msg)
	}
}

func (b *Bot) handleStart(msg *tgbotapi.Message) {
	text := "Hello! I'm your todo bot.\n\n" +
		"Commands:\n" +
		"/add Buy milk in 2h — add task (default: now)\n" +
		"/list — show pending tasks\n" +
		"/done 3 — mark task 3 complete\n" +
		"/delete 3 — delete task 3\n" +
		"/edit 3 New title — edit task 3\n" +
		"/delay 3 2h — delay task 3 for a custom duration (5m, 1h, 2h30m, 72h)"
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
	for _, t := range tasks {
		status := ""
		if t.Status == "delayed" && t.DelayUntil != nil {
			status = fmt.Sprintf(" ⏳ (back in %s)", formatFutureTime(*t.DelayUntil))
		} else if t.DueAt <= time.Now().UTC().Format("2006-01-02 15:04:05") {
			status = fmt.Sprintf(" 🔴 (overdue %s)", overdueSince(t.DueAt))
		} else {
			status = fmt.Sprintf(" ⏰ (%s)", formatFutureTime(t.DueAt))
		}
		sb.WriteString(fmt.Sprintf("%d. %s%s\n", t.ID, t.Title, status))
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

func (b *Bot) handleDelay(msg *tgbotapi.Message) {
	args := strings.TrimSpace(msg.CommandArguments())
	parts := strings.SplitN(args, " ", 2)

	var id int64
	var dur time.Duration

	if len(parts) >= 2 {
		// Explicit syntax: /delay <id> <duration>
		var err error
		id, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			b.sendText(msg.Chat.ID, "Usage: /delay 3 2h")
			return
		}
		dur, err = time.ParseDuration(parts[1])
		if err != nil {
			b.sendText(msg.Chat.ID, "Invalid duration. Examples: 5m, 1h, 2h30m, 72h (for 3 days)")
			return
		}
	} else if len(parts) == 1 && msg.ReplyToMessage != nil {
		// Reply-to syntax: /delay <duration> as a reply to a reminder
		dur, _ = time.ParseDuration(parts[0])
		if dur == 0 {
			b.sendText(msg.Chat.ID, "Invalid duration. Examples: 5m, 1h, 2h30m, 72h (for 3 days)")
			return
		}
		id = parseTaskIDFromText(msg.ReplyToMessage.Text)
		if id == 0 {
			b.sendText(msg.Chat.ID, "Could not find task. Use /delay <id> <duration> instead.")
			return
		}
	} else {
		b.sendText(msg.Chat.ID, "Usage: /delay 3 2h — delay task 3 for 2 hours\nOr reply to a reminder with /delay 2h")
		return
	}

	until := time.Now().UTC().Add(dur).Format("2006-01-02 15:04:05")
	if err := delayTask(b.db, id, msg.Chat.ID, until); err != nil {
		b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
		return
	}
	b.rm.StopReminder(id)
	b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d delayed for %s.", id, dur))
}

// parseTaskIDFromText extracts a task ID from text like "⏰ #3 Buy milk (due 5m ago)"
func parseTaskIDFromText(text string) int64 {
	re := regexp.MustCompile(`#(\d+)`)
	m := re.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	return id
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
	if !inputHasTime(parts[1]) {
		dueAt = "" // title-only edit, preserve existing due_at
	}
	if err := editTask(b.db, id, msg.Chat.ID, title, dueAt); err != nil {
		b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
		return
	}
	b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d updated.", id))
}

func (b *Bot) handleCallback(query *tgbotapi.CallbackQuery) {
	parts := strings.SplitN(query.Data, ":", 3)
	if len(parts) < 2 {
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
		if err := delayTask(b.db, taskID, query.Message.Chat.ID, until); err != nil {
			b.answerCallback(query.ID, "Error")
			return
		}
		b.rm.StopReminder(taskID)
		b.answerCallback(query.ID, "Snoozed 5 min")
		b.deleteMessage(query.Message.Chat.ID, query.Message.MessageID)

	case "delay_prompt":
		b.rm.StopReminder(taskID)
		// Temporarily delay the task so the reminder loop stops re-sending
		tempUntil := time.Now().UTC().Add(10 * time.Minute).Format("2006-01-02 15:04:05")
		delayTask(b.db, taskID, query.Message.Chat.ID, tempUntil)

		text := fmt.Sprintf("⏰ Task #%d — delay for how long?", taskID)
		keyboard := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("5 min", fmt.Sprintf("delay_preset:%d:5m", taskID)),
				tgbotapi.NewInlineKeyboardButtonData("1 hour", fmt.Sprintf("delay_preset:%d:1h", taskID)),
			),
		)
		edit := tgbotapi.NewEditMessageTextAndMarkup(query.Message.Chat.ID, query.Message.MessageID, text, keyboard)
		if _, err := b.api.Request(edit); err != nil {
			log.Printf("edit error: %v", err)
		}
		b.answerCallback(query.ID, "Pick a duration or reply with custom")

	case "delay_preset":
		if len(parts) < 3 {
			return
		}
		dur, err := time.ParseDuration(parts[2])
		if err != nil {
			return
		}
		until := time.Now().UTC().Add(dur).Format("2006-01-02 15:04:05")
		if err := delayTask(b.db, taskID, query.Message.Chat.ID, until); err != nil {
			b.answerCallback(query.ID, "Error")
			return
		}
		b.rm.StopReminder(taskID)
		b.answerCallback(query.ID, fmt.Sprintf("Delayed %s", dur))
		b.deleteMessage(query.Message.Chat.ID, query.Message.MessageID)
	}
}

func (b *Bot) handleDelayReply(msg *tgbotapi.Message) {
	if msg.ReplyToMessage == nil {
		return
	}
	id := parseTaskIDFromText(msg.ReplyToMessage.Text)
	if id == 0 {
		return
	}
	dur, err := time.ParseDuration(strings.TrimSpace(msg.Text))
	if err != nil || dur == 0 {
		b.sendText(msg.Chat.ID, "Invalid duration. Examples: 5m, 1h, 2h30m, 72h")
		return
	}
	until := time.Now().UTC().Add(dur).Format("2006-01-02 15:04:05")
	if err := delayTask(b.db, id, msg.Chat.ID, until); err != nil {
		b.sendText(msg.Chat.ID, fmt.Sprintf("Error: %v", err))
		return
	}
	b.rm.StopReminder(id)
	b.sendText(msg.Chat.ID, fmt.Sprintf("Task #%d delayed for %s.", id, dur))
}

// --- helpers ---

func (b *Bot) sendText(chatID int64, text string) {
	msg := tgbotapi.NewMessage(chatID, text)
	if _, err := b.api.Send(msg); err != nil {
		log.Printf("send error: %v", err)
	}
}

func (b *Bot) sendReminder(chatID int64, taskID int64, title string, dueAt string, delayCount int) (int, error) {
	suffix := ""
	if delayCount > 0 {
		suffix = fmt.Sprintf(" (delayed %d times)", delayCount)
	}
	text := fmt.Sprintf("⏰ #%d %s%s", taskID, title, suffix)
	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("✓ Done", fmt.Sprintf("done:%d", taskID)),
			tgbotapi.NewInlineKeyboardButtonData("⏰ Delay", fmt.Sprintf("delay_prompt:%d", taskID)),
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

// inputHasTime checks if the input contains a time expression
// (e.g., "in 2h", "tomorrow", "now") rather than a bare title.
func inputHasTime(input string) bool {
	lower := strings.ToLower(input)
	return strings.Contains(lower, " in ") ||
		strings.HasSuffix(lower, " tomorrow") ||
		strings.HasSuffix(lower, " now") ||
		strings.HasPrefix(lower, "in ") ||
		strings.HasPrefix(lower, "tomorrow") ||
		input == "now"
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
