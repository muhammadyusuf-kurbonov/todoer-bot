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
