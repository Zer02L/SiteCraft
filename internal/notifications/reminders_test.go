package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

type captureRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (c captureRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return c.fn(req)
}

func TestCheckBookingReminders(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	// Update settings with telegram credentials
	st, err := repo.GetSiteSettings(ctx)
	if err != nil {
		t.Fatalf("failed to get site settings: %v", err)
	}
	st.TelegramBotToken = "test_token"
	st.TelegramChatID = "test_chat"
	if err := repo.UpsertSiteSettings(ctx, st); err != nil {
		t.Fatalf("failed to upsert site settings: %v", err)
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

	// 2. Target lead in 100 min window (with HTML chars to verify escaping)
	targetDate := now.Add(100 * time.Minute)
	_, _ = repo.CreateLead(ctx, models.Lead{
		Name:        "<script>Клиент</script> <b>2Часа</b>",
		Phone:       "+7<999>2220002",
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

	var sentText string
	reset := SetHTTPClient(&http.Client{
		Transport: captureRoundTripper{fn: func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			var payload struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(raw, &payload)
			sentText = payload.Text
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}},
	})
	defer reset()

	CheckBookingReminders(ctx, repo)
	if strings.Contains(sentText, "<script>") || strings.Contains(sentText, "<999>") {
		t.Fatalf("unescaped HTML leaked into Telegram reminder: %s", sentText)
	}
	if !strings.Contains(sentText, "&lt;script&gt;") {
		t.Errorf("expected escaped HTML in Telegram reminder, got: %s", sentText)
	}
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
