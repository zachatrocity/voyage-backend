package extractor

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var monthMap = map[string]time.Month{
	"jan":       time.January,
	"january":   time.January,
	"feb":       time.February,
	"february":  time.February,
	"mar":       time.March,
	"march":     time.March,
	"apr":       time.April,
	"april":     time.April,
	"may":       time.May,
	"jun":       time.June,
	"june":      time.June,
	"jul":       time.July,
	"july":      time.July,
	"aug":       time.August,
	"august":    time.August,
	"sep":       time.September,
	"sept":      time.September,
	"september": time.September,
	"oct":       time.October,
	"october":   time.October,
	"nov":       time.November,
	"november":  time.November,
	"dec":       time.December,
	"december":  time.December,
}

const (
	monthPattern   = `(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:t(?:ember)?)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)`
	weekdayPattern = `(?:(?:Mon|Tue(?:s)?|Wed(?:nes)?|Thu(?:rs)?|Fri|Sat(?:ur)?|Sun)(?:day)?,?\s+)?`
	rangeSep       = `(?:\s*(?:-|–|—|\bto\b|\bthrough\b|\bthru\b)\s*)`
)

var (
	// Ranges:
	// 1. "July 11, 2026 - July 18, 2026"
	reRangeFullBoth = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})` + rangeSep + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})\b`)
	// 2. "October 3 - October 5, 2026" or "Oct 3 to Oct 5, 2026"
	reRangeMonthMonthYear = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?` + rangeSep + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})\b`)
	// 3. "October 3-5, 2026" or "Oct 3–5, 2026"
	reRangeSameMonthYear = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?\s*(?:-|–|—|\bto\b)\s*(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})\b`)
	// 4. "March 17 - March 23" or "Oct 2 to Oct 6" (year-less)
	reRangeYearless = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?` + rangeSep + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b`)
	// 5. "03/17/2027 - 03/23/2027"
	reRangeNumeric = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})/(\d{2,4})` + rangeSep + `(\d{1,2})/(\d{1,2})/(\d{2,4})\b`)
	// 6. "2026-07-10 to 2026-07-18"
	reRangeISO = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})` + rangeSep + `(\d{4})-(\d{2})-(\d{2})\b`)

	// Single dates:
	reDateISO             = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	reDateUS              = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})/(\d{2,4})\b`)
	reDateNamedFull       = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})\b`)
	reDateDayMonthYear    = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(\d{1,2})(?:st|nd|rd|th)?\s+(` + monthPattern + `)\.?,?\s+(\d{4})\b`)
	reDateNamedYearless   = regexp.MustCompile(`(?i)` + weekdayPattern + `\b(` + monthPattern + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b`)
	reDateNumericYearless = regexp.MustCompile(`(?:^|[\s(\[-])(\d{1,2})/(\d{1,2})(?:$|[\s)\],.:;])`)

	// Times:
	reTime12 = regexp.MustCompile(`(?i)\b(1[0-2]|0?[1-9]):([0-5]\d)\s*([ap]\.?m\.?)\b`)
	reTime24 = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)\b`)
)

var ignoredDatePrefixes = []string{
	"confirmation date",
	"order date",
	"booking date",
	"booked on",
	"booked date",
	"purchase date",
	"purchased on",
	"date purchased",
	"issue date",
	"date issued",
	"issued on",
	"issued:",
	"invoice date",
	"statement date",
	"billing date",
	"payment date",
	"paid on",
	"transaction date",
	"receipt date",
	"sent on",
	"created on",
	"copyright",
	"©",
	"terms and conditions",
	"notice of incorporated terms",
}

func isIgnoredDateLine(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "" {
		return false
	}
	for _, kw := range ignoredDatePrefixes {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isIgnoredDateLabel(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(line, ":")))
	switch lower {
	case "confirmation date", "order date", "booking date", "booked on", "booked date",
		"purchase date", "issue date", "date issued", "issued", "invoice date",
		"statement date", "billing date", "payment date", "transaction date", "receipt date":
		return true
	}
	return false
}

func buildValidISO(year int, month time.Month, day int) (string, bool) {
	if year < 1990 || year > 2100 || month < 1 || month > 12 || day < 1 || day > 31 {
		return "", false
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || t.Month() != month || t.Day() != day {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func expandYear(y int) int {
	if y < 100 {
		return 2000 + y
	}
	return y
}

// resolveYearlessDate resolves a month/day without an explicit year relative to sentDate:
// same year if on or after (sentDate - 7 days), otherwise next year.
func resolveYearlessDate(month time.Month, day int, sentDate time.Time) (string, bool) {
	if sentDate.IsZero() {
		return "", false
	}
	ref := time.Date(sentDate.UTC().Year(), sentDate.UTC().Month(), sentDate.UTC().Day(), 0, 0, 0, 0, time.UTC)
	cutoff := ref.AddDate(0, 0, -7)

	year := ref.Year()
	cand := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if cand.Month() == month && cand.Day() == day && !cand.Before(cutoff) {
		return cand.Format("2006-01-02"), true
	}
	year++
	cand = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if cand.Month() == month && cand.Day() == day {
		return cand.Format("2006-01-02"), true
	}
	return "", false
}

func parseMonthName(raw string) (time.Month, bool) {
	m, ok := monthMap[strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))]
	return m, ok
}

// parseDateRange attempts to extract a start and end ISO date from s.
func parseDateRange(s string, sentDate time.Time) (string, string, bool) {
	if m := reRangeISO.FindStringSubmatch(s); m != nil {
		y1, _ := strconv.Atoi(m[1])
		mo1, _ := strconv.Atoi(m[2])
		d1, _ := strconv.Atoi(m[3])
		y2, _ := strconv.Atoi(m[4])
		mo2, _ := strconv.Atoi(m[5])
		d2, _ := strconv.Atoi(m[6])
		s1, ok1 := buildValidISO(y1, time.Month(mo1), d1)
		s2, ok2 := buildValidISO(y2, time.Month(mo2), d2)
		if ok1 && ok2 {
			return s1, s2, true
		}
	}

	if m := reRangeFullBoth.FindStringSubmatch(s); m != nil {
		mo1, ok1 := parseMonthName(m[1])
		d1, _ := strconv.Atoi(m[2])
		y1, _ := strconv.Atoi(m[3])
		mo2, ok2 := parseMonthName(m[4])
		d2, _ := strconv.Atoi(m[5])
		y2, _ := strconv.Atoi(m[6])
		if ok1 && ok2 {
			s1, v1 := buildValidISO(y1, mo1, d1)
			s2, v2 := buildValidISO(y2, mo2, d2)
			if v1 && v2 {
				return s1, s2, true
			}
		}
	}

	if m := reRangeMonthMonthYear.FindStringSubmatch(s); m != nil {
		mo1, ok1 := parseMonthName(m[1])
		d1, _ := strconv.Atoi(m[2])
		mo2, ok2 := parseMonthName(m[3])
		d2, _ := strconv.Atoi(m[4])
		y2, _ := strconv.Atoi(m[5])
		if ok1 && ok2 {
			y1 := y2
			if mo1 > mo2 {
				y1 = y2 - 1
			}
			s1, v1 := buildValidISO(y1, mo1, d1)
			s2, v2 := buildValidISO(y2, mo2, d2)
			if v1 && v2 {
				return s1, s2, true
			}
		}
	}

	if m := reRangeSameMonthYear.FindStringSubmatch(s); m != nil {
		mo, ok := parseMonthName(m[1])
		d1, _ := strconv.Atoi(m[2])
		d2, _ := strconv.Atoi(m[3])
		y, _ := strconv.Atoi(m[4])
		if ok {
			s1, v1 := buildValidISO(y, mo, d1)
			s2, v2 := buildValidISO(y, mo, d2)
			if v1 && v2 {
				return s1, s2, true
			}
		}
	}

	if m := reRangeNumeric.FindStringSubmatch(s); m != nil {
		mo1, _ := strconv.Atoi(m[1])
		d1, _ := strconv.Atoi(m[2])
		y1, _ := strconv.Atoi(m[3])
		mo2, _ := strconv.Atoi(m[4])
		d2, _ := strconv.Atoi(m[5])
		y2, _ := strconv.Atoi(m[6])
		s1, v1 := buildValidISO(expandYear(y1), time.Month(mo1), d1)
		s2, v2 := buildValidISO(expandYear(y2), time.Month(mo2), d2)
		if v1 && v2 {
			return s1, s2, true
		}
	}

	if m := reRangeYearless.FindStringSubmatch(s); m != nil {
		mo1, ok1 := parseMonthName(m[1])
		d1, _ := strconv.Atoi(m[2])
		mo2, ok2 := parseMonthName(m[3])
		d2, _ := strconv.Atoi(m[4])
		if ok1 && ok2 {
			s1, v1 := resolveYearlessDate(mo1, d1, sentDate)
			if v1 {
				t1, _ := time.Parse("2006-01-02", s1)
				y2 := t1.Year()
				if mo2 < mo1 || (mo2 == mo1 && d2 < d1) {
					y2++
				}
				if s2, v2 := buildValidISO(y2, mo2, d2); v2 {
					return s1, s2, true
				}
			}
		}
	}

	return "", "", false
}

// parseDate extracts a single ISO date (YYYY-MM-DD) from s.
func parseDate(s string, sentDate time.Time) (string, bool) {
	if m := reDateISO.FindStringSubmatch(s); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if iso, ok := buildValidISO(y, time.Month(mo), d); ok {
			return iso, true
		}
	}

	if m := reDateNamedFull.FindStringSubmatch(s); m != nil {
		if mo, ok := parseMonthName(m[1]); ok {
			d, _ := strconv.Atoi(m[2])
			y, _ := strconv.Atoi(m[3])
			if iso, ok := buildValidISO(y, mo, d); ok {
				return iso, true
			}
		}
	}

	if m := reDateDayMonthYear.FindStringSubmatch(s); m != nil {
		if mo, ok := parseMonthName(m[2]); ok {
			d, _ := strconv.Atoi(m[1])
			y, _ := strconv.Atoi(m[3])
			if iso, ok := buildValidISO(y, mo, d); ok {
				return iso, true
			}
		}
	}

	if m := reDateUS.FindStringSubmatch(s); m != nil {
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		if iso, ok := buildValidISO(expandYear(y), time.Month(mo), d); ok {
			return iso, true
		}
	}

	if m := reDateNamedYearless.FindStringSubmatch(s); m != nil {
		if mo, ok := parseMonthName(m[1]); ok {
			d, _ := strconv.Atoi(m[2])
			if iso, ok := resolveYearlessDate(mo, d, sentDate); ok {
				return iso, true
			}
		}
	}

	return "", false
}

// parseSubjectDate parses full dates, ranges, or numeric MM/DD dates (e.g. "03/17") from an email subject.
func parseSubjectDate(subject string, sentDate time.Time) (startISO, endISO string, ok bool) {
	if s1, s2, found := parseDateRange(subject, sentDate); found {
		return s1, s2, true
	}
	if s1, found := parseDate(subject, sentDate); found {
		return s1, "", true
	}
	if m := reDateNumericYearless.FindStringSubmatch(subject); m != nil {
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		if mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			if iso, found := resolveYearlessDate(time.Month(mo), d, sentDate); found {
				return iso, "", true
			}
		}
	}
	return "", "", false
}

// extractTime parses and normalizes a clock time (e.g. "08:45 PM" -> "8:45 PM", "16:00" -> "4:00 PM").
func extractTime(s string) string {
	if m := reTime12.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		min := m[2]
		meridiem := strings.ToUpper(strings.ReplaceAll(m[3], ".", ""))
		return fmt.Sprintf("%d:%s %s", h, min, meridiem)
	}
	if m := reTime24.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		min := m[2]
		if h >= 0 && h <= 23 {
			meridiem := "AM"
			h12 := h
			if h == 0 {
				h12 = 12
			} else if h == 12 {
				meridiem = "PM"
			} else if h > 12 {
				h12 = h - 12
				meridiem = "PM"
			}
			return fmt.Sprintf("%d:%s %s", h12, min, meridiem)
		}
	}
	return ""
}

// TimeToMinutes converts a normalized or raw clock time string to minutes since midnight (0..1439).
// Returns -1 if t cannot be parsed.
func TimeToMinutes(t string) int {
	t = strings.TrimSpace(t)
	if t == "" {
		return -1
	}
	if m := reTime12.FindStringSubmatch(t); m != nil {
		h, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		meridiem := strings.ToUpper(strings.ReplaceAll(m[3], ".", ""))
		if meridiem == "AM" {
			if h == 12 {
				h = 0
			}
		} else {
			if h != 12 {
				h += 12
			}
		}
		return h*60 + min
	}
	if m := reTime24.FindStringSubmatch(t); m != nil {
		h, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		return h*60 + min
	}
	return -1
}

// daysBetween returns the positive number of calendar days from startISO to endISO, or 0 if invalid.
func daysBetween(startISO, endISO string) int {
	if startISO == "" || endISO == "" {
		return 0
	}
	t1, err1 := time.Parse("2006-01-02", startISO)
	t2, err2 := time.Parse("2006-01-02", endISO)
	if err1 != nil || err2 != nil || !t2.After(t1) {
		return 0
	}
	return int(t2.Sub(t1).Hours() / 24)
}

// findFallbackTravelDate scans non-ignored lines (and subject as last resort) for a travel date.
func findFallbackTravelDate(doc normalizedDoc, sentDate time.Time) (startISO, endISO string) {
	skipNext := false
	for _, line := range doc.lines {
		if skipNext {
			skipNext = false
			continue
		}
		if isIgnoredDateLabel(line) {
			skipNext = true
			continue
		}
		if isIgnoredDateLine(line) {
			continue
		}
		if s1, s2, ok := parseDateRange(line, sentDate); ok {
			return s1, s2
		}
		if s1, ok := parseDate(line, sentDate); ok {
			return s1, ""
		}
	}

	if s1, s2, ok := parseSubjectDate(doc.subject, sentDate); ok {
		return s1, s2
	}
	return "", ""
}
