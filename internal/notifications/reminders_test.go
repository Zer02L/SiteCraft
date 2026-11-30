package notifications

import (
	"context"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

func TestCheckBookingReminders(t *testing.T) {
	repo, sqlDB, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	// Update settings with telegram credentials
	_, err := sqlDB.ExecContext(ctx, "UPDATE site_settings SET telegram_bot_token = 'test_token', telegram_chat_id = 'test_chat'")
	if err != nil {
		t.Fatalf("failed to update site settings: %v", err)
	}

	now := time.Now()

	// 1. Far away lead
	_, _ = repo.CreateLead(ctx, models.Lead{
		Name:        "Клиент Далеко",
		Phone:       "+79991110001",
		Status:      "новая",
		BookingDate: now.Add(24 * time.Hour).Format("2006-01-02"),
		BookingTime: now.Add(24 * time.Hour).Format("15:04"),
	})

	// 2. Target lead in 100 min window
	targetDate := now.Add(100 * time.Minute)
	_, _ = repo.CreateLead(ctx, models.Lead{
		Name:        "Клиент 2Часа",
		Phone:       "+79992220002",
		Status:      "подтверждена",
		BookingDate: targetDate.Format("2006-01-02"),
		BookingTime: targetDate.Format("15:04"),
	})

	// 3. Cancelled lead in window
	_, _ = repo.CreateLead(ctx, models.Lead{
		Name:        "Клиент Отменен",
		Phone:       "+79993330003",
		Status:      "отменена",
		BookingDate: targetDate.Format("2006-01-02"),
		BookingTime: targetDate.Format("15:04"),
	})

	// Execute check without panics
	CheckBookingReminders(ctx, repo)
}

func TestGenerateICS_RFC5545(t *testing.T) {
	start := time.Date(2026, 12, 15, 14, 30, 0, 0, time.UTC)
	end := start.Add(90 * time.Minute)
	stamp := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	ics := GenerateICS(CalendarEvent{
		UID:         "lead-123@sitecraft.local",
		Summary:     "Консультация; аудит, настройка\\проверка",
		Description: "Строка 1\nСтрока 2",
		Location:    "г. Москва, ул. Тверская, д. 1",
		StartTime:   start,
		EndTime:     end,
		Timestamp:   stamp,
	})

	if !strings.Contains(ics, "\r\n") {
		t.Errorf("expected CRLF line endings per RFC 5545")
	}
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n",
		"VERSION:2.0\r\n",
		"UID:lead-123@sitecraft.local\r\n",
		"DTSTAMP:20261130T100000Z\r\n",
		"DTSTART:20261215T143000Z\r\n",
		"DTEND:20261215T160000Z\r\n",
		`SUMMARY:Консультация\; аудит\, настройка\\проверка`,
		`DESCRIPTION:Строка 1\nСтрока 2`,
		`LOCATION:г. Москва\, ул. Тверская\, д. 1`,
		"BEGIN:VALARM\r\n",
		"END:VEVENT\r\n",
		"END:VCALENDAR\r\n",
	} {
		if !strings.Contains(ics, want) {
			t.Errorf("ICS output missing %q:\n%s", want, ics)
		}
	}
}
