package extractor

import (
	"regexp"
	"strings"
	"time"
)

var (
	reCheckInLabel  = regexp.MustCompile(`(?i)^check[\s-]?in(?:\s+date)?\s*[:\-]?\s*(.*)$`)
	reCheckOutLabel = regexp.MustCompile(`(?i)^check[\s-]?out(?:\s+date)?\s*[:\-]?\s*(.*)$`)
	reCheckInInline = regexp.MustCompile(`(?i)\bcheck[\s-]?in(?:\s+date)?\s*[:\-]\s*([^|\n]{4,60})`)
	reCheckOutInl   = regexp.MustCompile(`(?i)\bcheck[\s-]?out(?:\s+date)?\s*[:\-]\s*([^|\n]{4,60})`)
	reRoomLabel     = regexp.MustCompile(`(?i)^(?:room\s*type|room|accommodation|suite\s*type)\s*[:\-]\s*(.*)$`)
	reAddressLabel  = regexp.MustCompile(`(?i)^(?:hotel\s+address|property\s+address|address)\s*[:\-]\s*(.*)$`)
	rePropertyLabel = regexp.MustCompile(`(?i)^(?:property(?:\s+name)?|hotel(?:\s+name)?|resort(?:\s+name)?)\s*[:\-]\s*(.*)$`)
	reStayAt        = regexp.MustCompile(`(?i)(?:your\s+stay\s+at|welcoming\s+you\s+to|reservation\s+at|staying\s+at)\s+([A-Z][A-Za-z0-9 '&.\-]{2,60}?)(?:\s+(?:is\s+confirmed|resort\s+is|\-|\!|\.|,|check))`)
	reStayRange     = regexp.MustCompile(`(?i)\bstay\s*:?\s*([^\n|]{5,60})`)
	reHotelKeyword  = regexp.MustCompile(`(?i)\b(?:hotel|resort|inn|lodge|suites?|marriott|hilton|hyatt|sheraton|westin|ritz|four\s+seasons|intercontinental|crowne|holiday\s+inn|hampton|courtyard|fairfield|doubletree|embassy|waldorf|conrad|kimpton|airbnb|vrbo|villa|palace|grand\s+californian|pixar\s+place|paradise\s+pier)\b`)
	reHotelConfirm  = regexp.MustCompile(`(?i)\bhotel\s+confirmation\s+(?:number|code|#)\b`)
)

func extractHotel(doc normalizedDoc, sentDate time.Time, category string) (*HotelDetails, bool) {
	var h HotelDetails
	checkInIdx := -1
	hasHotelConfirmLabel := reHotelConfirm.MatchString(doc.flatText)

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]
		lower := strings.ToLower(line)

		// Skip payment/terms references like "Due at Check-In"
		if strings.HasPrefix(lower, "due at check") || strings.Contains(lower, "check-in time is after") {
			continue
		}

		// Check-In
		if h.CheckInDate == "" {
			if m := reCheckInLabel.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if d, ok := parseDate(val, sentDate); ok {
					h.CheckInDate = d
					h.CheckInTime = extractTime(val)
					checkInIdx = i
				}
			} else if m := reCheckInInline.FindStringSubmatch(line); m != nil {
				if d, ok := parseDate(m[1], sentDate); ok {
					h.CheckInDate = d
					h.CheckInTime = extractTime(m[1])
					checkInIdx = i
				}
			}
		}

		// Check-Out
		if h.CheckOutDate == "" {
			if m := reCheckOutLabel.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if d, ok := parseDate(val, sentDate); ok {
					h.CheckOutDate = d
					h.CheckOutTime = extractTime(val)
				}
			} else if m := reCheckOutInl.FindStringSubmatch(line); m != nil {
				if d, ok := parseDate(m[1], sentDate); ok {
					h.CheckOutDate = d
					h.CheckOutTime = extractTime(m[1])
				}
			}
		}

		// Room Type
		if h.RoomType == "" {
			if m := reRoomLabel.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 90 && !isIgnoredDateLine(val) {
					h.RoomType = cleanLine(val)
				}
			}
		}

		// Address
		if h.Address == "" {
			if m := reAddressLabel.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if val != "" && len(val) <= 140 {
					h.Address = cleanLine(val)
				}
			}
		}

		// Property Name (explicit label)
		if h.PropertyName == "" {
			if m := rePropertyLabel.FindStringSubmatch(line); m != nil {
				val := strings.TrimSpace(m[1])
				if val == "" && i+1 < len(doc.lines) {
					val = doc.lines[i+1]
				}
				if isValidPropertyName(val) {
					h.PropertyName = cleanPropertyName(val)
				}
			}
		}
	}

	// Fallback: "Stay: Oct 2 – Oct 6, 2026" if Check-In / Check-Out missing.
	if h.CheckInDate == "" || h.CheckOutDate == "" {
		for _, source := range []string{doc.flatText, doc.subject} {
			if m := reStayRange.FindStringSubmatch(source); m != nil {
				if s1, s2, ok := parseDateRange(m[1], sentDate); ok {
					if h.CheckInDate == "" {
						h.CheckInDate = s1
					}
					if h.CheckOutDate == "" {
						h.CheckOutDate = s2
					}
					break
				}
			}
		}
	}

	// Property name heuristics when no explicit "Property:" label existed:
	// 1. "Your stay at <Property>", "welcoming you to <Property>", "Reservation at <Property>"
	if h.PropertyName == "" {
		for _, text := range []string{doc.flatText, doc.subject} {
			if m := reStayAt.FindStringSubmatch(text); m != nil && isValidPropertyName(m[1]) {
				h.PropertyName = cleanPropertyName(m[1])
				break
			}
		}
	}
	// 2. Line right above Check-In matching hotel/property keywords (e.g. "Disneyland Hotel" right above "Check-In:").
	if h.PropertyName == "" && checkInIdx > 0 {
		for back := 1; back <= 3 && checkInIdx-back >= 0; back++ {
			cand := doc.lines[checkInIdx-back]
			if reHotelKeyword.MatchString(cand) && isValidPropertyName(cand) {
				h.PropertyName = cleanPropertyName(cand)
				break
			}
		}
	}
	// 3. Any concise line in the first 25 lines with a hotel keyword if we already confirmed hotel dates.
	if h.PropertyName == "" && (h.CheckInDate != "" || hasHotelConfirmLabel) {
		limit := minInt(25, len(doc.lines))
		for i := 0; i < limit; i++ {
			cand := doc.lines[i]
			if reHotelKeyword.MatchString(cand) && isValidPropertyName(cand) &&
				!strings.Contains(strings.ToLower(cand), "reservations") &&
				!strings.Contains(strings.ToLower(cand), "confirmation") &&
				!strings.Contains(strings.ToLower(cand), "offer") {
				h.PropertyName = cleanPropertyName(cand)
				break
			}
		}
	}

	if h.CheckInDate != "" && h.CheckOutDate != "" {
		h.Nights = daysBetween(h.CheckInDate, h.CheckOutDate)
	}

	strongSignal := (h.CheckInDate != "" && h.CheckOutDate != "") ||
		hasHotelConfirmLabel ||
		(h.CheckInDate != "" && h.RoomType != "")

	if !strongSignal && category != "hotel" {
		return nil, false
	}

	if h.PropertyName == "" && h.CheckInDate == "" && h.RoomType == "" {
		return nil, false
	}

	return &h, strongSignal
}

func isValidPropertyName(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) < 3 || len(s) > 75 {
		return false
	}
	lower := strings.ToLower(s)
	for _, reject := range []string{
		"go to my", "visit the my", "terms and conditions", "check-in", "check out",
		"confirmation number", "order date", "room type", "reservation confirmed",
		"your order", "thank you", "rate per night", "your stay at", "we look forward",
		"welcoming you", "is confirmed",
	} {
		if strings.Contains(lower, reject) {
			return false
		}
	}
	return true
}

func cleanPropertyName(raw string) string {
	s := cleanLine(raw)
	s = strings.TrimRight(s, "!.,;:-–— ")
	return strings.TrimSpace(s)
}
