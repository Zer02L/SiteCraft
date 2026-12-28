package notifications

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"sitecraft/internal/data"
)

// CalendarEvent describes an appointment exported as an RFC 5545 iCalendar event.
type CalendarEvent struct {
	UID         string
	Summary     string
	Description string
	Location    string
	StartTime   time.Time
	EndTime     time.Time
	Timestamp   time.Time
}

func escapeICSText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\r\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\n`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, ";", `\;`)
	s = strings.ReplaceAll(s, ",", `\,`)
	return s
}

// GenerateICS renders a valid RFC 5545 VCALENDAR payload using CRLF line endings and UTC timestamps.
func GenerateICS(ev CalendarEvent) string {
	now := ev.Timestamp.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	start := ev.StartTime.UTC()
	if start.IsZero() {
		start = now.Add(24 * time.Hour).Truncate(time.Hour)
	}
	end := ev.EndTime.UTC()
	if !end.After(start) {
		end = start.Add(1 * time.Hour)
	}
	uid := strings.TrimSpace(ev.UID)
	if uid == "" {
		uid = "sitecraft-" + strconv.FormatInt(now.UnixNano(), 10) + "@sitecraft.local"
	}
	summary := strings.TrimSpace(ev.Summary)
	if summary == "" {
		summary = "Запись на прием"
	}
	desc := strings.TrimSpace(ev.Description)
	if desc == "" {
		desc = "Консультация специалиста"
	}

	var b strings.Builder
	writeLine := func(line string) {
		b.WriteString(line)
		b.WriteString("\r\n")
	}

	writeLine("BEGIN:VCALENDAR")
	writeLine("VERSION:2.0")
	writeLine("PRODID:-//SiteCraft//Appointment//RU")
	writeLine("CALSCALE:GREGORIAN")
	writeLine("METHOD:PUBLISH")
	writeLine("BEGIN:VEVENT")
	writeLine("UID:" + escapeICSText(uid))
	writeLine("DTSTAMP:" + now.Format("20060102T150405Z"))
	writeLine("DTSTART:" + start.Format("20060102T150405Z"))
	writeLine("DTEND:" + end.Format("20060102T150405Z"))
	writeLine("SUMMARY:" + escapeICSText(summary))
	writeLine("DESCRIPTION:" + escapeICSText(desc))
	if loc := strings.TrimSpace(ev.Location); loc != "" {
		writeLine("LOCATION:" + escapeICSText(loc))
	}
	writeLine("STATUS:CONFIRMED")
	writeLine("BEGIN:VALARM")
	writeLine("ACTION:DISPLAY")
	writeLine("DESCRIPTION:" + escapeICSText("Напоминание: "+summary))
	writeLine("TRIGGER:-PT1H")
	writeLine("END:VALARM")
	writeLine("END:VEVENT")
	writeLine("END:VCALENDAR")
	return b.String()
}

var (
	sentReminders   = make(map[string]time.Time)
	sentRemindersMu sync.Mutex
)

// CheckBookingReminders scans upcoming bookings at NOW() + 2 hours horizon and dispatches notifications.
func CheckBookingReminders(ctx context.Context, repo *data.Repository) {
	settings, err := repo.GetSiteSettings(ctx)
	if err != nil || settings.TelegramBotToken == "" || settings.TelegramChatID == "" {
		return
	}

	leads, err := repo.GetLeads(ctx)
	if err != nil || len(leads) == 0 {
		return
	}

	now := time.Now()

	// Clean up old sent reminders older than 24 hours
	sentRemindersMu.Lock()
	for id, t := range sentReminders {
		if now.Sub(t) > 24*time.Hour {
			delete(sentReminders, id)
		}
	}
	sentRemindersMu.Unlock()

	for _, l := range leads {
		if l.Status != "новая" && l.Status != "подтверждена" {
			continue
		}
		dateStr := strings.TrimSpace(l.BookingDate)
		timeStr := strings.TrimSpace(l.BookingTime)
		if dateStr == "" || timeStr == "" {
			continue
		}

		visitTime, err := time.ParseInLocation("2006-01-02 15:04", dateStr+" "+timeStr, time.Local)
		if err != nil {
			continue
		}

		diff := visitTime.Sub(now)
		// Horizon NOW() + 2 hours: check bookings between 80 min and 140 min
		if diff >= 80*time.Minute && diff <= 140*time.Minute {
			sentRemindersMu.Lock()
			_, alreadySent := sentReminders[l.ID]
			if !alreadySent {
				sentReminders[l.ID] = now
			}
			sentRemindersMu.Unlock()

			if alreadySent {
				continue
			}

			msg := fmt.Sprintf(
				"🔔 <b>Напоминание о записи</b>\nКлиент: %s (%s)\nВремя: %s %s",
				html.EscapeString(l.Name),
				html.EscapeString(l.Phone),
				html.EscapeString(dateStr),
				html.EscapeString(timeStr),
			)
			slog.Info("Sending booking reminder", "lead_id", l.ID, "client", l.Name)

			bodyData := map[string]interface{}{
				"chat_id":    settings.TelegramChatID,
				"text":       msg,
				"parse_mode": "HTML",
			}
			SendTelegramMessage(settings.TelegramBotToken, bodyData)
		}
	}
}

// CheckArticlesSchedule invalidates articles cache periodically so scheduled posts appear.
func CheckArticlesSchedule(repo *data.Repository) {
	if repo != nil {
		repo.Cache().InvalidateArticles()
	}
}
