package extractor

import (
	"regexp"
	"strings"
	"time"
)

var carrierNames = map[string]string{
	"WN": "Southwest Airlines",
	"DL": "Delta Air Lines",
	"UA": "United Airlines",
	"AA": "American Airlines",
	"AS": "Alaska Airlines",
	"B6": "JetBlue",
	"NK": "Spirit Airlines",
	"F9": "Frontier Airlines",
	"HA": "Hawaiian Airlines",
	"AC": "Air Canada",
	"BA": "British Airways",
	"LH": "Lufthansa",
	"AF": "Air France",
	"KL": "KLM",
	"SY": "Sun Country Airlines",
	"G4": "Allegiant Air",
	"WS": "WestJet",
	"EK": "Emirates",
	"QR": "Qatar Airways",
	"SQ": "Singapore Airlines",
	"QF": "Qantas",
	"NH": "ANA",
	"JL": "Japan Airlines",
}

var (
	reFlightBlockHeader = regexp.MustCompile(`(?i)^(?:flight|leg|segment)\s+\d+\s*:?`)
	reFlatFlightSplit   = regexp.MustCompile(`(?i)\b(?:flight|leg)\s+\d+\s*:`)
	reFlightNumExplicit = regexp.MustCompile(`(?i)\bflight\s*(?:number|no\.?|#)?\s*:?\s*([A-Z0-9]{2})[-\s#]+(\d{1,4})\b`)
	reFlightNumDash     = regexp.MustCompile(`\b([A-Z]{2})-(\d{1,4})\b`)
	reDuration          = regexp.MustCompile(`(?i)(?:est\.?\s*travel\s*time|travel\s*time|duration|flight\s*time)\s*:?\s*(\d+\s*h(?:r|rs|our|ours)?(?:\s*\d+\s*m(?:in|ins)?)?|\d+\s*m(?:in|ins)?)`)
	reSeat              = regexp.MustCompile(`(?i)\bseat\s*:?\s*(\d{1,2}[A-K])\b`)
	reDepartsInline     = regexp.MustCompile(`(?i)\bDEPARTS?\s+([A-Z]{3})\s+(\d{1,2}:\d{2}\s*[AP]\.?M\.?)\s+([A-Za-z][A-Za-z .'-]{1,30}?)(?:\s+(?:ARRIVES?|FLIGHT|Flight|Book|View|Terminal|Gate|Seat|Nonstop|\|)|$)`)
	reArrivesInline     = regexp.MustCompile(`(?i)\bARRIVES?\s+([A-Z]{3})\s+(\d{1,2}:\d{2}\s*[AP]\.?M\.?)\s+([A-Za-z][A-Za-z .'-]{1,30}?)(?:\s+(?:Flight|FLIGHT|Book|View|Terminal|Gate|Seat|Est\.|Nonstop|\|)|$)`)
	reCodeTimeLine      = regexp.MustCompile(`^([A-Z]{3})\s+(\d{1,2}:\d{2}\s*(?:[AP]\.?M\.?)?)(?:\s+(.+))?$`)
	reCityRoute         = regexp.MustCompile(`(?i)([A-Z][A-Za-z .'-]{1,28}?)\s*\(([A-Z]{3})\)\s*(?:->|→|–|—|-|\bto\b)\s*([A-Z][A-Za-z .'-]{1,28}?)\s*\(([A-Z]{3})\)`)
	reDepartingArriving = regexp.MustCompile(`(?i)departing\s+([A-Z][A-Za-z .'-]{1,28}?)\s*\(([A-Z]{3})\).*?arriving\s+(?:in\s+)?([A-Z][A-Za-z .'-]{1,28}?)\s*\(([A-Z]{3})\)`)
	reCodeRoute         = regexp.MustCompile(`\b([A-Z]{3})\s*(?:->|→|⇄|\bto\b)\s*([A-Z]{3})\b`)
	reDepTimeLabel      = regexp.MustCompile(`(?i)\bdeparture(?:\s+time)?\s*:?\s*(\d{1,2}:\d{2}\s*(?:[AP]\.?M\.?)?)`)
	reArrTimeLabel      = regexp.MustCompile(`(?i)\barrival(?:\s+time)?\s*:?\s*(\d{1,2}:\d{2}\s*(?:[AP]\.?M\.?)?)`)
	reTimeSpan          = regexp.MustCompile(`(?i)\b(\d{1,2}:\d{2}\s*[AP]\.?M\.?)\s*(?:-|–|—|\bto\b)\s*(\d{1,2}:\d{2}\s*[AP]\.?M\.?)\b`)
	reDepAtTime         = regexp.MustCompile(`(?i)departing\b[^.\n]{0,80}?\bat\s+(\d{1,2}:\d{2}\s*[AP]\.?M\.?)`)
	reArrAtTime         = regexp.MustCompile(`(?i)arriving\b[^.\n]{0,80}?\bat\s+(\d{1,2}:\d{2}\s*[AP]\.?M\.?)`)
)

// nonAirportCodes prevents common 3-letter uppercase English words from matching airport routes.
var nonAirportCodes = map[string]struct{}{
	"THE": {}, "AND": {}, "FOR": {}, "YOU": {}, "ARE": {}, "OUR": {}, "ALL": {}, "NEW": {},
	"DAY": {}, "NOW": {}, "GET": {}, "HAS": {}, "NOT": {}, "BUT": {}, "CAN": {}, "ONE": {},
	"TWO": {}, "USD": {}, "EUR": {}, "GBP": {}, "TAX": {}, "FEE": {}, "PNR": {}, "EST": {},
	"PST": {}, "CST": {}, "MST": {}, "UTC": {}, "GMT": {}, "MON": {}, "TUE": {}, "WED": {},
	"THU": {}, "FRI": {}, "SAT": {}, "SUN": {}, "JAN": {}, "FEB": {}, "MAR": {}, "APR": {},
	"MAY": {}, "JUN": {}, "JUL": {}, "AUG": {}, "SEP": {}, "OCT": {}, "NOV": {}, "DEC": {},
	"AGE": {}, "QTY": {}, "RRN": {}, "EXT": {}, "APT": {}, "MIN": {}, "MAX": {}, "VIA": {},
}

func isValidIATA(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	_, bad := nonAirportCodes[code]
	return !bad
}

func inferAirline(carrierCode string, doc normalizedDoc) string {
	if name, ok := carrierNames[strings.ToUpper(carrierCode)]; ok {
		return name
	}
	domainAirline := map[string]string{
		"southwest.com": "Southwest Airlines",
		"delta.com":     "Delta Air Lines",
		"united.com":    "United Airlines",
		"aa.com":        "American Airlines",
		"alaskaair.com": "Alaska Airlines",
		"jetblue.com":   "JetBlue",
		"spirit.com":    "Spirit Airlines",
		"frontier.com":  "Frontier Airlines",
		"aircanada.com": "Air Canada",
	}
	for dom, name := range domainAirline {
		if domainMatches(doc.fromDomain, dom) {
			return name
		}
	}
	if doc.fromName != "" && !strings.Contains(strings.ToLower(doc.fromName), "tripit") {
		return doc.fromName
	}
	return ""
}

func isFlightDomain(domain string) bool {
	return domainMatches(domain,
		"delta.com", "united.com", "aa.com", "southwest.com",
		"alaskaair.com", "spirit.com", "jetblue.com", "frontier.com",
		"aircanada.com", "britishairways.com", "lufthansa.com", "hawaiianairlines.com",
	)
}

func extractFlights(doc normalizedDoc, sentDate time.Time, category string) []FlightSegment {
	// 1. Try structured multi-leg block parsing (handles Southwest, JetBlue, Alaska, multi-leg tables).
	segments := extractFlightBlocks(doc, sentDate)
	if len(segments) > 0 {
		return deduplicateFlights(segments)
	}

	// 2. Try single-leg / inline key-value airline format (Delta, United, American, generic).
	seg, ok := extractSingleFlight(doc, sentDate, category)
	if ok {
		return []FlightSegment{seg}
	}

	return nil
}

func extractFlightBlocks(doc normalizedDoc, sentDate time.Time) []FlightSegment {
	// Check line-based blocks first.
	var blockStarts []int
	for i, line := range doc.lines {
		if reFlightBlockHeader.MatchString(line) {
			blockStarts = append(blockStarts, i)
		}
	}

	var segments []FlightSegment
	if len(blockStarts) > 0 {
		for idx, start := range blockStarts {
			end := len(doc.lines)
			if idx+1 < len(blockStarts) {
				end = blockStarts[idx+1]
			}
			// Cap block length so trailing navigation/footer doesn't bleed into the last segment.
			if end-start > 22 {
				end = start + 22
			}
			if seg, ok := parseFlightBlockLines(doc.lines[start:end], doc, sentDate); ok {
				segments = append(segments, seg)
			}
		}
	}

	// Fallback to splitting flatText by "Flight 1:", "Flight 2:", etc. if line blocks didn't yield results.
	if len(segments) == 0 {
		locs := reFlatFlightSplit.FindAllStringIndex(doc.flatText, -1)
		for idx, loc := range locs {
			start := loc[0]
			end := len(doc.flatText)
			if idx+1 < len(locs) {
				end = locs[idx+1][0]
			}
			if end-start > 500 {
				end = start + 500
			}
			chunk := doc.flatText[start:end]
			if seg, ok := parseFlightBlockFlat(chunk, doc, sentDate); ok {
				segments = append(segments, seg)
			}
		}
	}

	return segments
}

func parseFlightBlockLines(lines []string, doc normalizedDoc, sentDate time.Time) (FlightSegment, bool) {
	var seg FlightSegment
	joined := strings.Join(lines, " ")

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		upper := strings.ToUpper(strings.TrimSpace(line))

		if seg.DepartureDate == "" && !isIgnoredDateLine(line) {
			if d, ok := parseDate(line, sentDate); ok {
				seg.DepartureDate = d
			}
		}

		if seg.Duration == "" {
			if m := reDuration.FindStringSubmatch(line); m != nil {
				seg.Duration = cleanLine(m[1])
			}
		}

		if seg.Seat == "" {
			if m := reSeat.FindStringSubmatch(line); m != nil {
				seg.Seat = strings.ToUpper(m[1])
			}
		}

		// Match "FLIGHT" followed by carrier + number on same or subsequent lines.
		if seg.FlightNumber == "" {
			if upper == "FLIGHT" {
				// Look ahead up to 3 lines for carrier code and flight number.
				look := strings.Join(lines[i:minInt(i+4, len(lines))], " ")
				if m := reFlightNumExplicit.FindStringSubmatch(look); m != nil {
					carrier := strings.ToUpper(m[1])
					seg.FlightNumber = carrier + " " + m[2]
					seg.Airline = inferAirline(carrier, doc)
				}
			} else if m := reFlightNumExplicit.FindStringSubmatch(line); m != nil {
				carrier := strings.ToUpper(m[1])
				seg.FlightNumber = carrier + " " + m[2]
				seg.Airline = inferAirline(carrier, doc)
			}
		}

		// Match DEPARTS block.
		if (upper == "DEPARTS" || upper == "DEPART" || strings.HasPrefix(upper, "DEPARTS ")) && seg.DepartureAirport == "" {
			code, tm, city := parseEndpointLines(lines, i)
			if isValidIATA(code) {
				seg.DepartureAirport = code
				seg.DepartureTime = tm
				seg.DepartureCity = city
			}
		}

		// Match ARRIVES block.
		if (upper == "ARRIVES" || upper == "ARRIVE" || strings.HasPrefix(upper, "ARRIVES ")) && seg.ArrivalAirport == "" {
			code, tm, city := parseEndpointLines(lines, i)
			if isValidIATA(code) {
				seg.ArrivalAirport = code
				seg.ArrivalTime = tm
				seg.ArrivalCity = city
			}
		}
	}

	// Fill any gaps using inline flat-chunk parsing.
	if seg.DepartureAirport == "" || seg.ArrivalAirport == "" || seg.FlightNumber == "" {
		if flatSeg, ok := parseFlightBlockFlat(joined, doc, sentDate); ok {
			if seg.FlightNumber == "" {
				seg.FlightNumber = flatSeg.FlightNumber
			}
			if seg.Airline == "" {
				seg.Airline = flatSeg.Airline
			}
			if seg.DepartureAirport == "" {
				seg.DepartureAirport = flatSeg.DepartureAirport
			}
			if seg.DepartureTime == "" {
				seg.DepartureTime = flatSeg.DepartureTime
			}
			if seg.DepartureCity == "" {
				seg.DepartureCity = flatSeg.DepartureCity
			}
			if seg.ArrivalAirport == "" {
				seg.ArrivalAirport = flatSeg.ArrivalAirport
			}
			if seg.ArrivalTime == "" {
				seg.ArrivalTime = flatSeg.ArrivalTime
			}
			if seg.ArrivalCity == "" {
				seg.ArrivalCity = flatSeg.ArrivalCity
			}
			if seg.DepartureDate == "" {
				seg.DepartureDate = flatSeg.DepartureDate
			}
			if seg.Duration == "" {
				seg.Duration = flatSeg.Duration
			}
		}
	}

	if seg.Airline == "" {
		seg.Airline = inferAirline("", doc)
	}
	if seg.ArrivalDate == "" && seg.DepartureDate != "" {
		seg.ArrivalDate = seg.DepartureDate
	}

	if seg.DepartureAirport != "" && seg.ArrivalAirport != "" {
		return seg, true
	}
	return FlightSegment{}, false
}

func parseEndpointLines(lines []string, labelIdx int) (code, tm, city string) {
	// Check rest of label line first (e.g. "DEPARTS BOI 08:45 PM Boise").
	rest := strings.TrimSpace(regexp.MustCompile(`(?i)^(?:departs?|arrives?)\s*:?\s*`).ReplaceAllString(lines[labelIdx], ""))
	if m := reCodeTimeLine.FindStringSubmatch(rest); m != nil {
		code = m[1]
		tm = extractTime(m[2])
		city = cleanCityName(m[3])
		if city == "" && labelIdx+1 < len(lines) && isLikelyCityLine(lines[labelIdx+1]) {
			city = cleanCityName(lines[labelIdx+1])
		}
		return code, tm, city
	}

	// Otherwise inspect up to 3 subsequent lines.
	for j := labelIdx + 1; j < minInt(labelIdx+4, len(lines)); j++ {
		l := strings.TrimSpace(lines[j])
		up := strings.ToUpper(l)
		if up == "ARRIVES" || up == "ARRIVE" || up == "DEPARTS" || up == "DEPART" || reFlightBlockHeader.MatchString(l) {
			break
		}
		if code == "" {
			if m := reCodeTimeLine.FindStringSubmatch(l); m != nil {
				code = m[1]
				tm = extractTime(m[2])
				if m[3] != "" {
					city = cleanCityName(m[3])
				}
				continue
			}
			if isValidIATA(l) {
				code = l
				continue
			}
		}
		if tm == "" {
			if extracted := extractTime(l); extracted != "" {
				tm = extracted
				continue
			}
		}
		if code != "" && city == "" && isLikelyCityLine(l) {
			city = cleanCityName(l)
		}
	}
	return code, tm, city
}

func parseFlightBlockFlat(chunk string, doc normalizedDoc, sentDate time.Time) (FlightSegment, bool) {
	var seg FlightSegment
	if d, ok := parseDate(chunk, sentDate); ok {
		seg.DepartureDate = d
	}
	if m := reDuration.FindStringSubmatch(chunk); m != nil {
		seg.Duration = cleanLine(m[1])
	}
	if m := reFlightNumExplicit.FindStringSubmatch(chunk); m != nil {
		carrier := strings.ToUpper(m[1])
		seg.FlightNumber = carrier + " " + m[2]
		seg.Airline = inferAirline(carrier, doc)
	}
	if m := reDepartsInline.FindStringSubmatch(chunk); m != nil && isValidIATA(m[1]) {
		seg.DepartureAirport = m[1]
		seg.DepartureTime = extractTime(m[2])
		seg.DepartureCity = cleanCityName(m[3])
	}
	if m := reArrivesInline.FindStringSubmatch(chunk); m != nil && isValidIATA(m[1]) {
		seg.ArrivalAirport = m[1]
		seg.ArrivalTime = extractTime(m[2])
		seg.ArrivalCity = cleanCityName(m[3])
	}
	if m := reSeat.FindStringSubmatch(chunk); m != nil {
		seg.Seat = strings.ToUpper(m[1])
	}
	if seg.Airline == "" {
		seg.Airline = inferAirline("", doc)
	}
	if seg.ArrivalDate == "" && seg.DepartureDate != "" {
		seg.ArrivalDate = seg.DepartureDate
	}
	if seg.DepartureAirport != "" && seg.ArrivalAirport != "" {
		return seg, true
	}
	return FlightSegment{}, false
}

func extractSingleFlight(doc normalizedDoc, sentDate time.Time, category string) (FlightSegment, bool) {
	var seg FlightSegment
	combined := doc.subject + "\n" + strings.Join(doc.lines, "\n")

	// Extract explicit flight number ("Flight: DL-442", "Flight DL 819", "DL-442").
	var carrier string
	if m := reFlightNumExplicit.FindStringSubmatch(combined); m != nil {
		carrier = strings.ToUpper(m[1])
		// Preserve hyphen style if present in original match, else space.
		if strings.Contains(m[0], "-") {
			seg.FlightNumber = carrier + "-" + m[2]
		} else {
			seg.FlightNumber = carrier + " " + m[2]
		}
	} else if category == "flight" || isFlightDomain(doc.fromDomain) {
		if m := reFlightNumDash.FindStringSubmatch(combined); m != nil {
			carrier = strings.ToUpper(m[1])
			seg.FlightNumber = carrier + "-" + m[2]
		}
	}

	// Only proceed with looser route matching if there is a genuine flight signal.
	hasFlightSignal := seg.FlightNumber != "" || category == "flight" || isFlightDomain(doc.fromDomain) ||
		strings.Contains(strings.ToLower(doc.subject), "flight") ||
		strings.Contains(strings.ToLower(doc.subject), "boarding") ||
		strings.Contains(strings.ToLower(doc.subject), "e-ticket")
	if !hasFlightSignal {
		return FlightSegment{}, false
	}

	// Extract route: "Atlanta (ATL) -> Miami (MIA)" or "Departing Atlanta (ATL) ... arriving Miami (MIA)"
	if m := reCityRoute.FindStringSubmatch(combined); m != nil && isValidIATA(m[2]) && isValidIATA(m[4]) && m[2] != m[4] {
		seg.DepartureCity = cleanCityName(m[1])
		seg.DepartureAirport = m[2]
		seg.ArrivalCity = cleanCityName(m[3])
		seg.ArrivalAirport = m[4]
	} else if m := reDepartingArriving.FindStringSubmatch(doc.flatText); m != nil && isValidIATA(m[2]) && isValidIATA(m[4]) && m[2] != m[4] {
		seg.DepartureCity = cleanCityName(m[1])
		seg.DepartureAirport = m[2]
		seg.ArrivalCity = cleanCityName(m[3])
		seg.ArrivalAirport = m[4]
	} else if m := reCodeRoute.FindStringSubmatch(combined); m != nil && isValidIATA(m[1]) && isValidIATA(m[2]) && m[1] != m[2] {
		seg.DepartureAirport = m[1]
		seg.ArrivalAirport = m[2]
	}

	// Extract flight date (ignoring booking/order/confirmation dates).
	for _, line := range doc.lines {
		if isIgnoredDateLine(line) || isIgnoredDateLabel(line) {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "date:") || strings.HasPrefix(lower, "departure date:") ||
			strings.HasPrefix(lower, "flight date:") || strings.Contains(lower, "departing") {
			if d, ok := parseDate(line, sentDate); ok {
				seg.DepartureDate = d
				break
			}
		}
	}
	if seg.DepartureDate == "" {
		if d, _ := findFallbackTravelDate(doc, sentDate); d != "" {
			seg.DepartureDate = d
		}
	}

	// Extract departure/arrival times.
	if m := reDepTimeLabel.FindStringSubmatch(combined); m != nil {
		seg.DepartureTime = extractTime(m[1])
	}
	if m := reArrTimeLabel.FindStringSubmatch(combined); m != nil {
		seg.ArrivalTime = extractTime(m[1])
	}
	if seg.DepartureTime == "" || seg.ArrivalTime == "" {
		if m := reTimeSpan.FindStringSubmatch(combined); m != nil {
			if seg.DepartureTime == "" {
				seg.DepartureTime = extractTime(m[1])
			}
			if seg.ArrivalTime == "" {
				seg.ArrivalTime = extractTime(m[2])
			}
		}
	}
	if seg.DepartureTime == "" {
		if m := reDepAtTime.FindStringSubmatch(doc.flatText); m != nil {
			seg.DepartureTime = extractTime(m[1])
		}
	}
	if seg.ArrivalTime == "" {
		if m := reArrAtTime.FindStringSubmatch(doc.flatText); m != nil {
			seg.ArrivalTime = extractTime(m[1])
		}
	}

	if m := reDuration.FindStringSubmatch(combined); m != nil {
		seg.Duration = cleanLine(m[1])
	}
	if m := reSeat.FindStringSubmatch(combined); m != nil {
		seg.Seat = strings.ToUpper(m[1])
	}

	seg.Airline = inferAirline(carrier, doc)
	if seg.ArrivalDate == "" && seg.DepartureDate != "" {
		seg.ArrivalDate = seg.DepartureDate
	}

	if (seg.DepartureAirport != "" && seg.ArrivalAirport != "") || (seg.FlightNumber != "" && seg.DepartureDate != "") {
		return seg, true
	}
	return FlightSegment{}, false
}

func isLikelyCityLine(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 || len(s) > 35 {
		return false
	}
	lower := strings.ToLower(s)
	for _, stop := range []string{"arrives", "departs", "flight", "book ", "view ", "help ", "terminal", "gate", "seat", "est.", "http"} {
		if strings.HasPrefix(lower, stop) {
			return false
		}
	}
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return false
		}
	}
	return true
}

func cleanCityName(s string) string {
	s = cleanLine(s)
	// Strip leading label prefixes like "Route:", "Flight: DL-442 —", "Departing"
	s = regexp.MustCompile(`(?i)^(?:route|from|to|departing|arriving|origin|destination)\s*:?\s*`).ReplaceAllString(s, "")
	if idx := strings.LastIndexAny(s, "—–|:"); idx != -1 {
		tail := strings.TrimSpace(s[idx+1:])
		if tail != "" {
			s = tail
		}
	}
	s = strings.Trim(s, " ,;:-–—|()")
	return strings.TrimSpace(s)
}

func deduplicateFlights(in []FlightSegment) []FlightSegment {
	seen := make(map[string]struct{}, len(in))
	out := make([]FlightSegment, 0, len(in))
	for _, f := range in {
		key := strings.ToUpper(strings.TrimSpace(f.FlightNumber)) + "|" + f.DepartureAirport + "|" + f.ArrivalAirport + "|" + f.DepartureDate + "|" + f.DepartureTime
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, f)
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
