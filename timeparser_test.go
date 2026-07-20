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
