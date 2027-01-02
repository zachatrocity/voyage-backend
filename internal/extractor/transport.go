package extractor

import (
	"regexp"
	"strings"
	"time"
)

var (
	reTransPickup  = regexp.MustCompile(`(?i)^(?:pick[\s-]?up(?:\s+location|\s+address)?|origin|departure\s+station|departs?|from\s+station)\s*[:\-]\s*(.*)$`)
	reTransDropoff = regexp.MustCompile(`(?i)^(?:drop[\s-]?off(?:\s+location|\s+address)?|destination|arrival\s+station|arrives?|to\s+station)\s*[:\-]\s*(.*)$`)
	reTransDate    = regexp.MustCompile(`(?i)^(?:trip\s+date|ride\s+date|travel\s+date|departure\s+date|date)\s*[:\-]\s*(.*)$`)
	reTransTime    = regexp.MustCompile(`(?i)^(?:pick[\s-]?up\s+time|departure\s+time|ride\s+time|time)\s*[:\-]\s*(.*)$`)
	reTransRoute   = regexp.MustCompile(`(?i)(?:from\s+)?([A-Z][A-Za-z0-9 .,'()\-]{2,45}?)\s*(?:->|→|\bto\b)\s*([A-Z][A-Za-z0-9 .,'()\-]{2,45})`)
)

func isTransportDomain(domain string) bool {
	return domainMatches(domain,
		"uber.com", "lyft.com", "amtrak.com", "brightline.com",
		"rome2rio.com", "greyhound.com", "flixbus.com", "eurostar.com", "trainline.com",
	)
}

func inferTransportProviderAndMode(doc normalizedDoc) (provider, mode string) {
	haystack := strings.ToLower(doc.fromDomain + " " + doc.fromName + " " + doc.subject + " " + doc.flatText[:minInt(400, len(doc.flatText))])
	switch {
	case strings.Contains(haystack, "uber"):
		return "Uber", "rideshare"
	case strings.Contains(haystack, "lyft"):
		return "Lyft", "rideshare"
	case strings.Contains(haystack, "amtrak"):
		return "Amtrak", "train"
	case strings.Contains(haystack, "brightline"):
		return "Brightline", "train"
	case strings.Contains(haystack, "eurostar"):
		return "Eurostar", "train"
	case strings.Contains(haystack, "trainline"):
		return "Trainline", "train"
	case strings.Contains(haystack, "greyhound"):
		return "Greyhound", "bus"
	case strings.Contains(haystack, "flixbus"):
		return "FlixBus", "bus"
	case strings.Contains(haystack, "shuttle") || strings.Contains(haystack, "airport transfer"):
		p := doc.fromName
		if p == "" {
			p = "Shuttle"
		}
		return p, "shuttle"
	case strings.Contains(haystack, "train") || strings.Contains(haystack, "rail"):
		p := doc.fromName
		if p == "" {
			p = "Rail"
		}
		return p, "train"
	case strings.Contains(haystack, "rideshare") || strings.Contains(haystack, "ride receipt"):
		return doc.fromName, "rideshare"
	case strings.Contains(haystack, "taxi") || strings.Contains(haystack, "cab"):
		return doc.fromName, "taxi"
	}
	return doc.fromName, ""
}

func extractTransport(doc normalizedDoc, sentDate time.Time, category string) (*TransportDetails, bool) {
	provider, mode := inferTransportProviderAndMode(doc)
	if !isTransportDomain(doc.fromDomain) && category != "transport" && mode == "" {
		return nil, false
	}

	t := TransportDetails{
		Provider: provider,
		Mode:     mode,
	}

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]
		if isIgnoredDateLine(line) || isIgnoredDateLabel(line) {
			continue
		}

		if t.PickupLocation == "" {
			if m := reTransPickup.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 120 {
					if t.Time == "" {
						t.Time = extractTime(val)
					}
					if t.Date == "" {
						if d, ok := parseDate(val, sentDate); ok {
							t.Date = d
						}
					}
					t.PickupLocation = cleanTransportLocation(val)
				}
				continue
			}
		}

		if t.DropoffLocation == "" {
			if m := reTransDropoff.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 120 {
					t.DropoffLocation = cleanTransportLocation(val)
				}
				continue
			}
		}

		if t.Date == "" {
			if m := reTransDate.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if d, ok := parseDate(val, sentDate); ok {
					t.Date = d
				}
				if t.Time == "" {
					t.Time = extractTime(val)
				}
				continue
			}
		}

		if t.Time == "" {
			if m := reTransTime.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				t.Time = extractTime(val)
			}
		}
	}

	// Fallback: "Route: Boston South Station -> New York Penn Station"
	if t.PickupLocation == "" && t.DropoffLocation == "" {
		for _, line := range doc.lines {
			lower := strings.ToLower(line)
			if strings.HasPrefix(lower, "route:") || strings.HasPrefix(lower, "trip:") || strings.Contains(line, "->") || strings.Contains(line, "→") {
				clean := regexp.MustCompile(`(?i)^(?:route|trip)\s*:\s*`).ReplaceAllString(line, "")
				if m := reTransRoute.FindStringSubmatch(clean); m != nil {
					t.PickupLocation = cleanTransportLocation(m[1])
					t.DropoffLocation = cleanTransportLocation(m[2])
					break
				}
			}
		}
	}

	if t.Date == "" {
		if d, _ := findFallbackTravelDate(doc, sentDate); d != "" {
			t.Date = d
		}
	}
	if t.Time == "" {
		for _, line := range doc.lines {
			if isIgnoredDateLine(line) {
				continue
			}
			if tm := extractTime(line); tm != "" {
				t.Time = tm
				break
			}
		}
	}

	strongSignal := isTransportDomain(doc.fromDomain) ||
		(t.Mode != "" && (t.PickupLocation != "" || t.DropoffLocation != ""))

	if !strongSignal && category != "transport" {
		return nil, false
	}

	if t.Provider == "" && t.PickupLocation == "" && t.DropoffLocation == "" && t.Date == "" {
		return nil, false
	}

	return &t, strongSignal
}

func cleanTransportLocation(raw string) string {
	s := cleanLine(raw)
	// Strip inline timestamp/date pipe suffixes like "Boston South Station | 8:15 AM"
	if idx := strings.Index(s, "|"); idx != -1 {
		head := strings.TrimSpace(s[:idx])
		if head != "" {
			s = head
		}
	}
	// Strip trailing "at 8:15 AM"
	s = regexp.MustCompile(`(?i)\s+at\s+\d{1,2}:\d{2}\s*(?:[AP]\.?M\.?)?$`).ReplaceAllString(s, "")
	return strings.Trim(s, " ,;:-–—")
}
