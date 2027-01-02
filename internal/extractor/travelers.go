package extractor

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reHonorificPrefix = regexp.MustCompile(`(?i)^(?:mr|mrs|ms|miss|dr|mx|prof)\.?\s+`)
	reTrailingParen   = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
	rePassengerLabel  = regexp.MustCompile(`(?i)^(?:passenger(?:\s+name)?|traveler(?:\s+name)?|traveller(?:\s+name)?|guest\s+name|primary\s+guest|registered\s+guest|primary\s+contact|driver(?:\s+name)?|renter(?:\s+name)?|ticket\s+holder|name\s+on\s+reservation)\s*[:\-]?\s*(.*)$`)
	reGuestAgeHeader  = regexp.MustCompile(`(?i)^guest\s*\(\s*age\b.*`)
	reHonorificLine   = regexp.MustCompile(`(?i)^(?:mr|mrs|ms|miss|dr|mx|prof)\.\s+(.+)$`)
	reFlatPassenger   = regexp.MustCompile(`(?i)\bPASSENGER\s+([A-Z][a-zA-Z'’-]+(?:\s+[A-Z][a-zA-Z'’-]+){1,3})`)
	reFlatHonorific   = regexp.MustCompile(`\b(?:Mr|Mrs|Ms|Miss|Dr|Mx)\.\s+([A-Z][a-zA-Z'’-]+(?:\s+[A-Z][a-zA-Z'’-]+){1,2})`)
)

var nonNameWords = map[string]struct{}{
	"hotel": {}, "hotels": {}, "resort": {}, "resorts": {}, "airline": {}, "airlines": {},
	"flight": {}, "flights": {}, "confirmation": {}, "reservation": {}, "reservations": {},
	"itinerary": {}, "booking": {}, "number": {}, "date": {}, "dates": {}, "check": {},
	"room": {}, "rooms": {}, "suite": {}, "suites": {}, "payment": {}, "subtotal": {},
	"total": {}, "contact": {}, "info": {}, "information": {}, "phone": {}, "address": {},
	"order": {}, "price": {}, "terms": {}, "conditions": {}, "disney": {}, "disneyland": {},
	"southwest": {}, "delta": {}, "united": {}, "american": {}, "marriott": {}, "hilton": {},
	"hyatt": {}, "hertz": {}, "enterprise": {}, "avis": {}, "universal": {}, "orlando": {},
	"royal": {}, "caribbean": {}, "carnival": {}, "uber": {}, "lyft": {}, "amtrak": {},
	"boise": {}, "diego": {}, "miami": {}, "atlanta": {}, "cabin": {}, "main": {},
	"view": {}, "account": {}, "help": {}, "center": {}, "privacy": {}, "policy": {},
	"friends": {}, "hello": {}, "thank": {}, "you": {}, "your": {}, "guest": {}, "guests": {},
	"passenger": {}, "passengers": {}, "traveler": {}, "travelers": {}, "primary": {},
	"card": {}, "visa": {}, "mastercard": {}, "express": {}, "offer": {}, "holiday": {},
	"member": {}, "cast": {}, "family": {}, "bedroom": {}, "departs": {}, "arrives": {},
	"est": {}, "travel": {}, "time": {}, "status": {}, "manage": {}, "age": {}, "adult": {},
	"child": {}, "children": {}, "night": {}, "nights": {}, "rate": {}, "tax": {}, "usd": {},
	"due": {}, "paid": {}, "charged": {}, "ending": {}, "auth": {}, "rrn": {}, "ticket": {},
	"tickets": {}, "park": {}, "admission": {}, "pickup": {}, "return": {}, "vehicle": {},
	"stateroom": {}, "ship": {}, "port": {}, "sailing": {}, "shuttle": {}, "transfer": {},
}

func cleanTravelerName(raw string) string {
	s := cleanLine(raw)
	s = reTrailingParen.ReplaceAllString(s, "")
	s = reHonorificPrefix.ReplaceAllString(s, "")
	// Stop before common inline labels if text was flattened.
	for _, stop := range []string{" PASSENGER ", " Passenger:", " Guest ", " Phone:", " Email:", " Confirmation", " Seat:", " Ticket", " Your itinerary"} {
		if idx := strings.Index(s, stop); idx > 0 {
			s = s[:idx]
		}
	}
	s = strings.Trim(s, " ,;:|•-–—.")
	s = cleanLine(s)
	if s == "" {
		return ""
	}

	parts := strings.Fields(s)
	if len(parts) < 2 || len(parts) > 4 {
		return ""
	}

	normalized := make([]string, 0, len(parts))
	for _, tok := range parts {
		if !isValidNameToken(tok) {
			return ""
		}
		lower := strings.ToLower(strings.TrimSuffix(tok, "."))
		if _, bad := nonNameWords[lower]; bad {
			return ""
		}
		normalized = append(normalized, normalizeNameToken(tok))
	}

	return strings.Join(normalized, " ")
}

func isValidNameToken(tok string) bool {
	runes := []rune(tok)
	if len(runes) == 0 || len(runes) > 24 {
		return false
	}
	// Allow single-letter middle initial with optional dot (e.g. "P" or "P.")
	if len(runes) == 1 {
		return unicode.IsUpper(runes[0])
	}
	if len(runes) == 2 && runes[1] == '.' {
		return unicode.IsUpper(runes[0])
	}

	hasLetter := false
	for i, r := range runes {
		if unicode.IsLetter(r) {
			hasLetter = true
			if i == 0 && !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if r == '-' || r == '\'' || r == '’' {
			continue
		}
		return false
	}
	return hasLetter
}

func normalizeNameToken(tok string) string {
	// Convert ALL-CAPS tokens (e.g. "ZACHARY") to Title Case while preserving normal mixed case (e.g. "McDonald").
	allUpper := true
	letterCount := 0
	for _, r := range tok {
		if unicode.IsLetter(r) {
			letterCount++
			if !unicode.IsUpper(r) {
				allUpper = false
				break
			}
		}
	}
	if allUpper && letterCount > 1 {
		lower := strings.ToLower(tok)
		runes := []rune(lower)
		upperNext := true
		for i, r := range runes {
			if upperNext && unicode.IsLetter(r) {
				runes[i] = unicode.ToUpper(r)
				upperNext = false
			} else if r == '-' || r == '\'' || r == '’' {
				upperNext = true
			}
		}
		return string(runes)
	}
	return tok
}

func extractTravelers(doc normalizedDoc) []string {
	var rawNames []string
	inGuestSection := false

	for i := 0; i < len(doc.lines); i++ {
		line := doc.lines[i]
		lower := strings.ToLower(line)

		if reGuestAgeHeader.MatchString(line) || lower == "guests" || lower == "guests:" || lower == "passengers" || lower == "passengers:" {
			inGuestSection = true
			continue
		}
		if strings.HasPrefix(lower, "payment") || strings.HasPrefix(lower, "subtotal") ||
			strings.HasPrefix(lower, "contact us") || strings.HasPrefix(lower, "your itinerary") {
			inGuestSection = false
		}

		// Pattern 1: "PASSENGER" / "Passenger:" / "Guest Name:" / "Traveler:" / "Primary Contact:"
		if m := rePassengerLabel.FindStringSubmatch(line); m != nil {
			val := strings.TrimSpace(m[1])
			if val == "" && i+1 < len(doc.lines) {
				val = doc.lines[i+1]
			}
			// Support comma-separated list on a single line (e.g. "Travelers: Alice Smith, Bob Smith").
			for _, seg := range strings.Split(val, ",") {
				if name := cleanTravelerName(seg); name != "" {
					rawNames = append(rawNames, name)
				}
			}
			continue
		}

		// Pattern 2: Honorific line ("Mr. Zach Russell", "Mrs. Meredith Russell") in or near guest section
		if m := reHonorificLine.FindStringSubmatch(line); m != nil {
			if inGuestSection || i > 0 {
				if name := cleanTravelerName(m[1]); name != "" {
					rawNames = append(rawNames, name)
				}
			}
			continue
		}
	}

	// Fallback scans on flatText for flattened plain-text bodies (no HTML lines).
	if len(rawNames) == 0 {
		for _, m := range reFlatPassenger.FindAllStringSubmatch(doc.flatText, -1) {
			if name := cleanTravelerName(m[1]); name != "" {
				rawNames = append(rawNames, name)
			}
		}
		for _, m := range reFlatHonorific.FindAllStringSubmatch(doc.flatText, -1) {
			if name := cleanTravelerName(m[1]); name != "" {
				rawNames = append(rawNames, name)
			}
		}
	}

	return MergeTravelers(rawNames)
}

// MergeTravelers deduplicates traveler names and fuzzy-merges shorter variants with
// fuller names sharing the same last name and matching/prefix first name
// (e.g. "Zach Russell" + "Zachary Paul Russell" -> "Zachary Paul Russell").
func MergeTravelers(lists ...[]string) []string {
	var merged []string
	for _, list := range lists {
		for _, raw := range list {
			name := cleanTravelerName(raw)
			if name == "" {
				continue
			}
			matchedIdx := -1
			for i, existing := range merged {
				if travelersMatch(existing, name) {
					matchedIdx = i
					break
				}
			}
			if matchedIdx == -1 {
				merged = append(merged, name)
			} else if isMoreSpecificName(name, merged[matchedIdx]) {
				merged[matchedIdx] = name
			}
		}
	}
	return merged
}

func travelersMatch(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	pa := strings.Fields(strings.ToLower(a))
	pb := strings.Fields(strings.ToLower(b))
	if len(pa) < 2 || len(pb) < 2 {
		return false
	}

	// Last names must match.
	if pa[len(pa)-1] != pb[len(pb)-1] {
		return false
	}

	// First names must match exactly or via prefix (length >= 3, e.g. "zach" / "zachary").
	fa, fb := pa[0], pb[0]
	firstMatch := fa == fb ||
		(len(fa) >= 3 && strings.HasPrefix(fb, fa)) ||
		(len(fb) >= 3 && strings.HasPrefix(fa, fb))
	if !firstMatch {
		return false
	}

	// If both have middle names, ensure they don't conflict.
	ma := pa[1 : len(pa)-1]
	mb := pb[1 : len(pb)-1]
	if len(ma) > 0 && len(mb) > 0 {
		if ma[0] != mb[0] && !strings.HasPrefix(ma[0], strings.TrimSuffix(mb[0], ".")) && !strings.HasPrefix(mb[0], strings.TrimSuffix(ma[0], ".")) {
			return false
		}
	}

	return true
}

func isMoreSpecificName(candidate, existing string) bool {
	pc := strings.Fields(candidate)
	pe := strings.Fields(existing)
	if len(pc) != len(pe) {
		return len(pc) > len(pe)
	}
	return len(candidate) > len(existing)
}
