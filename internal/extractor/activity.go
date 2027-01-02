package extractor

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reActTicketType = regexp.MustCompile(`(?i)^(?:ticket\s*type|tickets|pass\s*type|admission|package)\s*[:\-]\s*(.*)$`)
	reActValidDates = regexp.MustCompile(`(?i)^(?:valid\s+dates?|event\s+date|date|valid)\s*[:\-]\s*(.*)$`)
	reActTime       = regexp.MustCompile(`(?i)^(?:show\s*time|start\s*time|event\s*time|entry\s*time|doors|time)\s*[:\-]\s*(.*)$`)
	reActVenue      = regexp.MustCompile(`(?i)^(?:venue|park|location|attraction)\s*[:\-]\s*(.*)$`)
	reActName       = regexp.MustCompile(`(?i)^(?:event|experience|tour|activity|show)\s*[:\-]\s*(.*)$`)
	reActQtyLabel   = regexp.MustCompile(`(?i)^(?:quantity|qty|tickets?\s+count|number\s+of\s+tickets?)\s*[:\-]\s*(\d+)`)
	reActQtyInline  = regexp.MustCompile(`(?i)\b(\d{1,2})\s+(?:tickets?|passes?|admissions?)\b`)
)

func isActivityDomain(domain string) bool {
	return domainMatches(domain,
		"disney.com", "disneyonline.com", "universalorlando.com",
		"ticketmaster.com", "viator.com", "getyourguide.com", "eventbrite.com",
		"stubhub.com", "seatgeek.com", "axs.com",
	)
}

func extractActivity(doc normalizedDoc, sentDate time.Time, category string) (*ActivityDetails, bool) {
	var a ActivityDetails

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]
		if isIgnoredDateLine(line) || isIgnoredDateLabel(line) {
			continue
		}

		if a.TicketType == "" {
			if m := reActTicketType.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 120 {
					a.TicketType = cleanLine(val)
				}
			}
		}

		if a.Date == "" {
			if m := reActValidDates.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if s1, s2, ok := parseDateRange(val, sentDate); ok {
					a.Date = s1
					a.EndDate = s2
				} else if s1, ok := parseDate(val, sentDate); ok {
					a.Date = s1
				}
				if a.Time == "" {
					a.Time = extractTime(val)
				}
			}
		}

		if a.Time == "" {
			if m := reActTime.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				a.Time = extractTime(val)
			}
		}

		if a.Venue == "" {
			if m := reActVenue.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 100 {
					a.Venue = cleanLine(val)
				}
			}
		}

		if a.Name == "" {
			if m := reActName.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 100 {
					a.Name = cleanLine(val)
				}
			}
		}

		if a.Quantity == 0 {
			if m := reActQtyLabel.FindStringSubmatch(line); m != nil {
				if q, err := strconv.Atoi(m[1]); err == nil && q > 0 && q <= 99 {
					a.Quantity = q
				}
			}
		}
	}

	if a.Quantity == 0 {
		if m := reActQtyInline.FindStringSubmatch(doc.flatText); m != nil {
			if q, err := strconv.Atoi(m[1]); err == nil && q > 0 && q <= 99 {
				a.Quantity = q
			}
		}
	}

	// Derive Venue / Name from subject or From when not explicitly labeled.
	if a.Venue == "" && doc.fromName != "" {
		a.Venue = doc.fromName
	}
	if a.Name == "" {
		subj := doc.subject
		if idx := strings.Index(subj, " - "); idx != -1 {
			tail := strings.TrimSpace(subj[idx+3:])
			if tail != "" {
				a.Name = tail
			}
		}
		if a.Name == "" && a.TicketType != "" {
			a.Name = a.TicketType
		}
		if a.Name == "" && doc.subject != "" {
			a.Name = doc.subject
		}
	}

	if a.Date == "" {
		if s1, s2 := findFallbackTravelDate(doc, sentDate); s1 != "" {
			a.Date = s1
			if a.EndDate == "" {
				a.EndDate = s2
			}
		}
	}

	strongSignal := (a.TicketType != "" && a.Date != "") ||
		(isActivityDomain(doc.fromDomain) && (a.TicketType != "" || a.Date != ""))

	if !strongSignal && category != "activity" {
		return nil, false
	}

	if a.Name == "" && a.TicketType == "" && a.Date == "" {
		return nil, false
	}

	return &a, strongSignal
}
