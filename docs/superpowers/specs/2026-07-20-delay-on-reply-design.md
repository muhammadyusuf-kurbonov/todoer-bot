# Delay Task on Reply-to-Reminder

## Summary

Allow users to reply to a reminder notification and write `/delay <duration>` (e.g., `/delay 2h`) to snooze that specific task, without needing to specify a task ID.

## Changes

### 1. Reminder text format (`handler.go:sendReminder`)

Prepend `#<taskID>` to the reminder message text:

```
⏰ #3 Buy milk (due 5m ago)
```

### 2. `/delay` reply handling (`handler.go:handleDelay`)

When a `/delay` message is a reply to another message and has only a single duration argument (no task ID):

1. Check `msg.ReplyToMessage.Text` for a `#<id>` prefix
2. Parse the task ID from it
3. Apply delay to that task

The old explicit syntax `/delay 3 2h` continues to work unchanged.

### No new state

Task ID is embedded in message text (persisted by Telegram server), so this survives bot restarts. No in-memory maps or DB tables needed.

## Files touched

- `handler.go` — modify `sendReminder` text, modify `handleDelay` to detect reply-to
