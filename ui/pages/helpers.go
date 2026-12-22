package pages

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"sitecraft/internal/models"
)

// tagsToJSON serializes string slice to JSON array string for Alpine.js.
func tagsToJSON(tags []string) string {
	if len(tags) == 0 {
		return "[]"
	}
	b, err := json.Marshal(tags)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// escapeJSONString serializes string to JSON string literal for Alpine.js.
func escapeJSONString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

// countLeadsByStatus counts leads that are new and in-progress.
func countLeadsByStatus(leads []models.Lead) (newCount int, inProgressCount int) {
	for _, l := range leads {
		if l.Status == "новая" || l.Status == "" {
			newCount++
		} else if l.Status == "в обработке" {
			inProgressCount++
		}
	}
	return newCount, inProgressCount
}

// extractDigits returns only numeric digits from a string.
func extractDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// formatPhoneMask formats an arbitrary phone number into +7 (XXX) XXX-XX-XX format for display with x-mask.
func formatPhoneMask(phone string) string {
	d := extractDigits(phone)
	if len(d) == 11 && (d[0] == '7' || d[0] == '8') {
		return fmt.Sprintf("+7 (%s) %s-%s-%s", d[1:4], d[4:7], d[7:9], d[9:11])
	}
	if len(d) == 10 {
		return fmt.Sprintf("+7 (%s) %s-%s-%s", d[0:3], d[3:6], d[6:8], d[8:10])
	}
	return phone
}

// isTabActive checks if the given tabID is present among active modules.
func isTabActive(tabID string, modules []models.AdminTabModule) bool {
	for _, m := range modules {
		if m.ID == tabID {
			return true
		}
	}
	return false
}

// formatWhatsAppPhone returns standard international digits suitable for wa.me links.
func formatWhatsAppPhone(phone string) string {
	d := extractDigits(phone)
	if len(d) == 11 && d[0] == '8' {
		return "7" + d[1:]
	}
	return d
}

// getInitials returns a 2-letter uppercase initials string from a person's name.
func getInitials(name string) string {
	fields := strings.Fields(strings.TrimSpace(name))
	if len(fields) == 0 {
		return "КЛ"
	}
	r0 := []rune(fields[0])
	if len(fields) == 1 {
		if len(r0) >= 2 {
			return strings.ToUpper(string(r0[:2]))
		}
		return strings.ToUpper(string(r0))
	}
	r1 := []rune(fields[1])
	if len(r0) > 0 && len(r1) > 0 {
		return strings.ToUpper(string(r0[:1])) + strings.ToUpper(string(r1[:1]))
	}
	return strings.ToUpper(string(r0[:1]))
}

type adminModuleGroupDef struct {
	Key   string
	Label string
}

func adminModuleGroups() []adminModuleGroupDef {
	return []adminModuleGroupDef{
		{Key: "operations", Label: "Операции"},
		{Key: "content", Label: "Сайт и контент"},
		{Key: "system", Label: "Система"},
	}
}

func adminModuleGroup(id string) string {
	switch id {
	case "leads", "orders", "reviews":
		return "operations"
	case "blocks", "editor", "services", "coupons", "articles", "blog", "media", "careers", "contacts":
		return "content"
	default:
		return "system"
	}
}

func filterModulesByGroup(modules []models.AdminTabModule, group string) []models.AdminTabModule {
	var out []models.AdminTabModule
	for _, m := range modules {
		if adminModuleGroup(m.ID) == group {
			out = append(out, m)
		}
	}
	return out
}

func adminModulesLookupJSON(modules []models.AdminTabModule) string {
	m := make(map[string]string, len(modules))
	for _, mod := range modules {
		m[mod.ID] = mod.Title
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func activeModuleTitle(activeTab string, modules []models.AdminTabModule) string {
	for _, m := range modules {
		if m.ID == activeTab {
			return m.Title
		}
	}
	switch activeTab {
	case "media":
		return "Медиатека"
	case "settings":
		return "Настройки и SEO"
	default:
		return "Обзор"
	}
}

func computeLeadsAnalytics(leads []models.Lead) models.LeadsAnalytics {
	stats := models.LeadsAnalytics{Total: len(leads)}
	utmCounts := make(map[string]int)
	for _, l := range leads {
		if l.Payload == nil {
			continue
		}
		if ab, ok := l.Payload["ab_variant"].(string); ok {
			switch strings.ToUpper(strings.TrimSpace(ab)) {
			case "A":
				stats.VariantA++
			case "B":
				stats.VariantB++
			}
		}
		if src, ok := l.Payload["utm_source"].(string); ok {
			if clean := strings.TrimSpace(src); clean != "" {
				utmCounts[clean]++
			}
		}
	}
	if len(utmCounts) > 0 {
		list := make([]models.UTMSourceStat, 0, len(utmCounts))
		for k, v := range utmCounts {
			list = append(list, models.UTMSourceStat{Source: k, Count: v})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Count != list[j].Count {
				return list[i].Count > list[j].Count
			}
			return list[i].Source < list[j].Source
		})
		if len(list) > 5 {
			list = list[:5]
		}
		stats.TopUTM = list
	}
	return stats
}

func formatReviewDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("02.01.2006")
		}
	}
	return s
}

func isLongReview(comment string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(comment)) > 200
}

func reviewOrderRef(rev models.ReviewItem) string {
	if code := strings.TrimSpace(rev.OrderCode); code != "" {
		return code
	}
	return strings.TrimSpace(rev.OrderID)
}

func serviceActionURL(id, action, filter string) string {
	url := "/admin/services/" + id + "/" + action
	if filter == "active" || filter == "hidden" {
		sep := "?"
		if strings.Contains(action, "?") {
			sep = "&"
		}
		url += sep + "filter=" + filter
	}
	return url
}
