package extractor

import (
	"regexp"
	"strings"
	"time"
)

var (
	reCarPickupLoc    = regexp.MustCompile(`(?i)^(?:pick[\s-]?up\s+location|pickup\s+location|pick[\s-]?up\s+branch|pick[\s-]?up)\s*[:\-]\s*(.*)$`)
	reCarPickupTime   = regexp.MustCompile(`(?i)^(?:pick[\s-]?up\s+(?:date(?:\s*[/&]\s*time)?|time)|pickup\s+(?:date|time))\s*[:\-]\s*(.*)$`)
	reCarReturnTime   = regexp.MustCompile(`(?i)^(?:return\s+(?:date(?:\s*[/&]\s*time)?|time)|drop[\s-]?off\s+(?:date(?:\s*[/&]\s*time)?|time)|return)\s*[:\-]\s*(.*)$`)
	reCarVehicleClass = regexp.MustCompile(`(?i)^(?:vehicle\s+class|vehicle\s+type|vehicle|car\s+class|car\s+type)\s*[:\-]\s*(.*)$`)
	reCarCompanies    = []struct {
		pattern string
		name    string
	}{
		{"hertz", "Hertz"},
		{"enterprise", "Enterprise"},
		{"avis", "Avis"},
		{"budget", "Budget"},
		{"national", "National Car Rental"},
		{"alamo", "Alamo"},
		{"sixt", "Sixt"},
		{"dollar", "Dollar"},
		{"thrifty", "Thrifty"},
		{"turo", "Turo"},
	}
)

func isCarRentalDomain(domain string) bool {
	return domainMatches(domain,
		"hertz.com", "enterprise.com", "avis.com", "budget.com",
		"nationalcar.com", "alamo.com", "sixt.com", "dollar.com", "thrifty.com", "turo.com",
	)
}

func extractCarRental(doc normalizedDoc, sentDate time.Time, category string) (*CarRentalDetails, bool) {
	var c CarRentalDetails

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]

		if m := reCarPickupTime.FindStringSubmatch(line); m != nil {
			val := strings.TrimSpace(m[1])
			if val == "" && i+1 < len(doc.lines) {
				val = doc.lines[i+1]
			}
			if c.PickupDate == "" {
				if d, ok := parseDate(val, sentDate); ok {
					c.PickupDate = d
				}
			}
			if c.PickupTime == "" {
				c.PickupTime = extractTime(val)
			}
			continue
		}

		if m := reCarPickupLoc.FindStringSubmatch(line); m != nil {
			val := strings.TrimSpace(m[1])
			if val == "" && i+1 < len(doc.lines) {
				val = doc.lines[i+1]
			}
			if val != "" {
				// Handle combined "Orlando Airport (MCO) | October 2, 2026"
				locPart := val
				if idx := strings.Index(val, "|"); idx != -1 {
					locPart = strings.TrimSpace(val[:idx])
					datePart := strings.TrimSpace(val[idx+1:])
					if c.PickupDate == "" {
						if d, ok := parseDate(datePart, sentDate); ok {
							c.PickupDate = d
						}
					}
					if c.PickupTime == "" {
						c.PickupTime = extractTime(datePart)
					}
				}
				if c.PickupLocation == "" && locPart != "" {
					c.PickupLocation = cleanLine(locPart)
				}
			}
			continue
		}

		if m := reCarReturnTime.FindStringSubmatch(line); m != nil {
			val := strings.TrimSpace(m[1])
			if val == "" && i+1 < len(doc.lines) {
				val = doc.lines[i+1]
			}
			if c.ReturnDate == "" {
				if d, ok := parseDate(val, sentDate); ok {
					c.ReturnDate = d
				}
			}
			if c.ReturnTime == "" {
				c.ReturnTime = extractTime(val)
			}
			continue
		}

		if c.VehicleClass == "" {
			if m := reCarVehicleClass.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 100 {
					c.VehicleClass = cleanLine(val)
				}
			}
		}
	}

	// Detect rental company from domain, fromName, subject, or body.
	haystack := strings.ToLower(doc.fromDomain + " " + doc.fromName + " " + doc.subject)
	for _, rc := range reCarCompanies {
		if strings.Contains(haystack, rc.pattern) {
			c.Company = rc.name
			break
		}
	}
	if c.Company == "" && category == "car_rental" && doc.fromName != "" {
		c.Company = doc.fromName
	}

	strongSignal := isCarRentalDomain(doc.fromDomain) ||
		c.VehicleClass != "" ||
		(c.PickupLocation != "" && (c.PickupDate != "" || c.ReturnDate != ""))

	if !strongSignal && category != "car_rental" {
		return nil, false
	}

	if c.Company == "" && c.PickupLocation == "" && c.PickupDate == "" && c.VehicleClass == "" {
		return nil, false
	}

	return &c, strongSignal
}
