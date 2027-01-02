package extractor

import (
	"regexp"
	"strings"
	"time"
)

var (
	reCruiseShip      = regexp.MustCompile(`(?i)^(?:ship(?:\s+name)?|vessel)\s*[:\-]\s*(.*)$`)
	reCruiseAboard    = regexp.MustCompile(`(?i)\baboard\s+(?:the\s+)?([A-Z][A-Za-z0-9 '&.\-]{2,50}?)(?:\!|\.|,|\s+departing|\s+from|$)`)
	reCruisePort      = regexp.MustCompile(`(?i)^(?:embarkation\s+port|departure\s+port|embarkation)\s*[:\-]\s*(.*)$`)
	reCruiseSailing   = regexp.MustCompile(`(?i)^(?:sailing\s+dates?|sail\s+dates?|cruise\s+dates?|voyage\s+dates?)\s*[:\-]\s*(.*)$`)
	reCruiseStateroom = regexp.MustCompile(`(?i)^(?:stateroom|cabin(?:\s+number)?)\s*[:\-]\s*(.*)$`)
	cruiseLines       = []struct {
		pattern string
		name    string
	}{
		{"royalcaribbean", "Royal Caribbean"},
		{"royal caribbean", "Royal Caribbean"},
		{"carnival", "Carnival Cruise Line"},
		{"norwegian", "Norwegian Cruise Line"},
		{"ncl.com", "Norwegian Cruise Line"},
		{"princess", "Princess Cruises"},
		{"celebrity", "Celebrity Cruises"},
		{"disney cruise", "Disney Cruise Line"},
		{"holland america", "Holland America Line"},
		{"msc cruises", "MSC Cruises"},
		{"virgin voyages", "Virgin Voyages"},
	}
)

func isCruiseDomain(domain string) bool {
	return domainMatches(domain,
		"royalcaribbean.com", "carnival.com", "ncl.com", "princess.com",
		"celebritycruises.com", "hollandamerica.com", "msccruises.com", "virginvoyages.com",
	)
}

func extractCruise(doc normalizedDoc, sentDate time.Time, category string) (*CruiseDetails, bool) {
	var cr CruiseDetails

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]

		if cr.ShipName == "" {
			if m := reCruiseShip.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 80 {
					cr.ShipName = cleanLine(val)
				}
			}
		}

		if cr.EmbarkationPort == "" {
			if m := reCruisePort.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" {
					// Handle combined "PortMiami, July 11, 2026 | Stateroom #9244"
					portPart := val
					if idx := strings.Index(portPart, "|"); idx != -1 {
						portPart = strings.TrimSpace(portPart[:idx])
					}
					if cr.DepartureDate == "" {
						if d, ok := parseDate(val, sentDate); ok {
							cr.DepartureDate = d
						}
					}
					// Strip date suffix if port line contained a date.
					portPart = regexp.MustCompile(`(?i),?\s*`+monthPattern+`\.?\s+\d{1,2}.*$`).ReplaceAllString(portPart, "")
					cr.EmbarkationPort = strings.Trim(cleanLine(portPart), ", ")
				}
			}
		}

		if cr.DepartureDate == "" || cr.ReturnDate == "" {
			if m := reCruiseSailing.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if s1, s2, ok := parseDateRange(val, sentDate); ok {
					cr.DepartureDate = s1
					cr.ReturnDate = s2
				} else if s1, ok := parseDate(val, sentDate); ok && cr.DepartureDate == "" {
					cr.DepartureDate = s1
				}
			}
		}

		if cr.Stateroom == "" {
			if m := reCruiseStateroom.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 90 {
					cr.Stateroom = cleanLine(val)
				}
			}
		}
	}

	if cr.ShipName == "" {
		if m := reCruiseAboard.FindStringSubmatch(doc.flatText); m != nil {
			cr.ShipName = cleanLine(m[1])
		}
	}

	haystack := strings.ToLower(doc.fromDomain + " " + doc.fromName + " " + doc.subject + " " + doc.flatText[:minInt(400, len(doc.flatText))])
	for _, cl := range cruiseLines {
		if strings.Contains(haystack, cl.pattern) {
			cr.CruiseLine = cl.name
			break
		}
	}
	if cr.CruiseLine == "" && category == "cruise" && doc.fromName != "" {
		cr.CruiseLine = doc.fromName
	}

	strongSignal := isCruiseDomain(doc.fromDomain) ||
		(cr.ShipName != "" && (cr.EmbarkationPort != "" || cr.Stateroom != "" || cr.DepartureDate != "")) ||
		(cr.EmbarkationPort != "" && cr.Stateroom != "")

	if !strongSignal && category != "cruise" {
		return nil, false
	}

	if cr.ShipName == "" && cr.EmbarkationPort == "" && cr.Stateroom == "" && cr.DepartureDate == "" {
		return nil, false
	}

	return &cr, strongSignal
}
