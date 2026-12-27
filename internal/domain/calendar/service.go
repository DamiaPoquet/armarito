package calendar

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/plaindate"
)

// Service combines pantry expiry dates and planned meals into a shared kitchen calendar and .ics feed.
type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

// ListEvents returns all kitchen events (stock expirations + meal plan entries) within [from, to].
func (s *Service) ListEvents(ctx context.Context, from, to plaindate.PlainDate) ([]domain.CalendarEvent, error) {
	if from.IsZero() {
		from = plaindate.Today().AddDays(-7)
	}
	if to.IsZero() || to.Before(from) {
		to = from.AddDays(60)
	}
	r := s.store.Reader()
	events := []domain.CalendarEvent{}

	// 1. Stock lots with due dates in range (aggregated by product + date).
	sRows, err := r.QueryContext(ctx, `
		SELECT p.id, p.name, p.due_type, sl.best_before_date, SUM(sl.amount), qu.name, COALESCE(qu.name_plural, '')
		FROM stock_lots sl
		JOIN products p ON p.id = sl.product_id
		JOIN quantity_units qu ON qu.id = p.qu_id_stock
		WHERE sl.best_before_date IS NOT NULL AND sl.best_before_date >= ? AND sl.best_before_date <= ?
		GROUP BY p.id, sl.best_before_date
		ORDER BY sl.best_before_date ASC, p.name ASC
	`, from.String(), to.String())
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var pid int64
		var name, dueType, dueStr, unitName, unitPlural string
		var amt float64
		if err := sRows.Scan(&pid, &name, &dueType, &dueStr, &amt, &unitName, &unitPlural); err != nil {
			_ = sRows.Close()
			return nil, err
		}
		d, err := plaindate.Parse(dueStr)
		if err != nil {
			continue
		}
		cat := "stock_due"
		prefix := "Best before"
		if dueType == string(domain.DueTypeExpiration) {
			cat = "stock_expiration"
			prefix = "Expires"
		}
		unitLabel := domain.QuantityUnit{Name: unitName, NamePlural: unitPlural}.FormatName(amt)
		events = append(events, domain.CalendarEvent{
			ID:       fmt.Sprintf("stock-%d-%s", pid, dueStr),
			Category: cat,
			Title:    fmt.Sprintf("%s: %s (%.4g %s)", prefix, name, amt, unitLabel),
			Date:     d,
			AllDay:   true,
			Link:     fmt.Sprintf("/products/%d", pid),
		})
	}
	_ = sRows.Close()

	// 2. Meal plan entries in range.
	mRows, err := r.QueryContext(ctx, `
		SELECT m.id, m.day, COALESCE(sec.name, ''), COALESCE(sec.time_info, ''), m.entry_type,
		       m.recipe_id, COALESCE(r.name, ''), m.product_id, COALESCE(p.name, ''), m.note
		FROM meal_plan_entries m
		LEFT JOIN meal_plan_sections sec ON sec.id = m.section_id
		LEFT JOIN recipes r ON r.id = m.recipe_id
		LEFT JOIN products p ON p.id = m.product_id
		WHERE m.day >= ? AND m.day <= ?
		ORDER BY m.day ASC, COALESCE(sec.sort_order, 9999) ASC, m.id ASC
	`, from.String(), to.String())
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var id int64
		var dayStr, secName, timeInfo, entryType, recName, prodName, note string
		var recID, prodID sql.NullInt64
		if err := mRows.Scan(&id, &dayStr, &secName, &timeInfo, &entryType, &recID, &recName, &prodID, &prodName, &note); err != nil {
			_ = mRows.Close()
			return nil, err
		}
		d, err := plaindate.Parse(dayStr)
		if err != nil {
			continue
		}
		label := note
		link := "/meal-plan?week=" + dayStr
		switch entryType {
		case string(domain.MealPlanTypeRecipe):
			label = recName
			if recID.Valid {
				link = fmt.Sprintf("/recipes/%d/cook", recID.Int64)
			}
		case string(domain.MealPlanTypeProduct):
			label = prodName
			if prodID.Valid {
				link = fmt.Sprintf("/products/%d", prodID.Int64)
			}
		}
		title := label
		if secName != "" {
			title = secName + ": " + label
		}
		events = append(events, domain.CalendarEvent{
			ID:       fmt.Sprintf("meal-%d", id),
			Category: "meal_plan",
			Title:    title,
			Date:     d,
			TimeInfo: timeInfo,
			AllDay:   timeInfo == "",
			Link:     link,
			Detail:   note,
		})
	}
	_ = mRows.Close()

	sort.Slice(events, func(i, j int) bool {
		if cmp := events[i].Date.Compare(events[j].Date); cmp != 0 {
			return cmp < 0
		}
		if events[i].TimeInfo != events[j].TimeInfo {
			return events[i].TimeInfo < events[j].TimeInfo
		}
		return events[i].Title < events[j].Title
	})

	return events, nil
}

// GenerateICal formats upcoming kitchen events as a standard .ics calendar file.
func (s *Service) GenerateICal(ctx context.Context, from, to plaindate.PlainDate, baseURL string) (string, error) {
	events, err := s.ListEvents(ctx, from, to)
	if err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	baseURL = strings.TrimRight(baseURL, "/")

	var sb strings.Builder
	writeLine(&sb, "BEGIN:VCALENDAR")
	writeLine(&sb, "VERSION:2.0")
	writeLine(&sb, "PRODID:-//Armarito//Kitchen Calendar//EN")
	writeLine(&sb, "CALSCALE:GREGORIAN")
	writeLine(&sb, "X-WR-CALNAME:Armarito Kitchen")

	for _, ev := range events {
		writeLine(&sb, "BEGIN:VEVENT")
		writeLine(&sb, "UID:"+ev.ID+"@armarito.local")
		writeLine(&sb, "DTSTAMP:"+stamp)
		if !ev.AllDay && len(ev.TimeInfo) == 5 && ev.TimeInfo[2] == ':' {
			hhmm := ev.TimeInfo[0:2] + ev.TimeInfo[3:5]
			writeLine(&sb, fmt.Sprintf("DTSTART:%sT%s00", ev.Date.ICalDate(), hhmm))
		} else {
			writeLine(&sb, "DTSTART;VALUE=DATE:"+ev.Date.ICalDate())
			writeLine(&sb, "DTEND;VALUE=DATE:"+ev.Date.AddDays(1).ICalDate())
		}
		writeLine(&sb, "SUMMARY:"+escapeICal(ev.Title))
		writeLine(&sb, "CATEGORIES:"+strings.ToUpper(ev.Category))
		if ev.Detail != "" {
			writeLine(&sb, "DESCRIPTION:"+escapeICal(ev.Detail))
		}
		if baseURL != "" && ev.Link != "" {
			writeLine(&sb, "URL:"+baseURL+ev.Link)
		}
		writeLine(&sb, "END:VEVENT")
	}

	writeLine(&sb, "END:VCALENDAR")
	return sb.String(), nil
}

func escapeICal(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, ";", `\;`)
	s = strings.ReplaceAll(s, ",", `\,`)
	s = strings.ReplaceAll(s, "\r\n", `\n`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

// writeLine wraps long calendar lines at 75 bytes as required by the .ics format.
func writeLine(sb *strings.Builder, line string) {
	const maxOctets = 75
	b := []byte(line)
	for len(b) > maxOctets {
		// Split without breaking UTF-8 rune boundaries.
		cut := maxOctets
		for cut > 0 && (b[cut]&0xC0) == 0x80 {
			cut--
		}
		sb.Write(b[:cut])
		sb.WriteString("\r\n ")
		b = b[cut:]
	}
	sb.Write(b)
	sb.WriteString("\r\n")
}
