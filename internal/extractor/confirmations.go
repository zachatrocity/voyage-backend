package extractor

import (
	"regexp"
	"strings"
)

var (
	reLabeledConfirmation = regexp.MustCompile(`(?i)\b(?:hotel\s+confirmation\s+(?:number|no\.?|code|#)|confirmation\s*(?:number|no\.?|code|id|#)|reservation\s*(?:number|no\.?|code|id|#)|booking\s*(?:reference|ref\.?|number|no\.?|code|id|#)|record\s+locator|pnr|itinerary\s*(?:number|no\.?|#)|order\s*(?:number|no\.?|#)|ticket\s*(?:number|no\.?|#)|reference\s*(?:number|no\.?|#))\s*[:#]?\s*([A-Za-z0-9][A-Za-z0-9-]{3,19})\b`)
	reLabelOnlyConfirm    = regexp.MustCompile(`(?i)^(?:hotel\s+confirmation\s+(?:number|no\.?|code|#)|confirmation\s*(?:number|no\.?|code|id|#)|reservation\s*(?:number|no\.?|code|id|#)|booking\s*(?:reference|ref\.?|number|no\.?|code|id|#)|record\s+locator|pnr|order\s*(?:number|no\.?|#))\s*[:#]?$`)
	reSubjectParenCode    = regexp.MustCompile(`\((#?[A-Za-z0-9]{5,12})\)`)
	reFlightCodeLike      = regexp.MustCompile(`^[A-Z]{2}-\d{1,4}$`)
	rePureYearLike        = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	reDateLikeCode        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$|^\d{1,2}[-/]\d{1,2}[-/]\d{2,4}$`)
)

var confirmationStopwords = map[string]struct{}{
	"NUMBER": {}, "CODE": {}, "DATE": {}, "TIME": {}, "EMAIL": {}, "PHONE": {},
	"DETAILS": {}, "CONFIRMED": {}, "PENDING": {}, "CANCELLED": {}, "CANCELED": {},
	"RECEIVED": {}, "RECEIPT": {}, "ITINERARY": {}, "SUMMARY": {}, "PLEASE": {},
	"ONLINE": {}, "HOTEL": {}, "FLIGHT": {}, "TICKET": {}, "TICKETS": {}, "TOTAL": {},
	"PRICE": {}, "CHECK": {}, "ORDER": {}, "GUEST": {}, "ADULT": {}, "CHILD": {},
	"NONE": {}, "NULL": {}, "TRUE": {}, "FALSE": {}, "ROUNDTRIP": {}, "ONEWAY": {},
	"UPDATED": {}, "RESERVATION": {}, "BOOKING": {}, "CONFIRMATION": {}, "RENTAL": {},
	"CRUISE": {}, "CABIN": {}, "SUITE": {}, "EXPRESS": {}, "STANDARD": {}, "MOBILE": {},
	"STATUS": {}, "CHANGE": {}, "CHANGES": {}, "VIEW": {}, "PRINT": {}, "MANAGE": {},
}

func isValidConfirmationCode(raw string, fromSubjectParen bool) bool {
	code := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	code = strings.TrimRight(code, ".,;:!)")
	if len(code) < 5 || len(code) > 16 {
		return false
	}
	if reDateLikeCode.MatchString(code) || rePureYearLike.MatchString(code) {
		return false
	}
	upper := strings.ToUpper(code)
	if reFlightCodeLike.MatchString(upper) {
		return false
	}
	if _, stop := confirmationStopwords[upper]; stop {
		return false
	}

	hasDigit := false
	hasLetter := false
	hasLower := false
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c >= '0' && c <= '9':
			hasDigit = true
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c >= 'a' && c <= 'z':
			hasLetter = true
			hasLower = true
		case c == '-':
			// allowed inside alphanumeric booking refs (e.g., ABC-1234)
		default:
			return false
		}
	}

	// Reject plain English words with lowercase letters and no digits.
	if hasLower && !hasDigit {
		return false
	}

	if fromSubjectParen {
		// Parenthetical codes in subjects must either have a digit (e.g. COU6MM, #20090708)
		// or be a 6-character all-uppercase PNR-like token.
		if !hasDigit && !(hasLetter && len(code) == 6 && !hasLower) {
			return false
		}
	} else {
		// Labeled codes must have a digit or be a 5-8 char uppercase code.
		if !hasDigit && !(hasLetter && len(code) >= 5 && len(code) <= 8 && !hasLower) {
			return false
		}
	}

	return true
}

func cleanConfirmationCode(raw string) string {
	code := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	code = strings.TrimRight(code, ".,;:!)")
	return strings.ToUpper(code)
}

func extractConfirmationCode(doc normalizedDoc) string {
	// 1. Scan structured lines for explicit confirmation labels.
	for i, line := range doc.lines {
		lower := strings.ToLower(line)
		// Skip lines that are actually "Confirmation date: ..."
		if strings.Contains(lower, "confirmation date") || strings.Contains(lower, "order date") {
			continue
		}

		for _, m := range reLabeledConfirmation.FindAllStringSubmatch(line, -1) {
			if isValidConfirmationCode(m[1], false) {
				return cleanConfirmationCode(m[1])
			}
		}

		// Handle label alone on one line and value on the next line.
		if reLabelOnlyConfirm.MatchString(strings.TrimSpace(line)) && i+1 < len(doc.lines) {
			nextTok := strings.Fields(doc.lines[i+1])
			if len(nextTok) > 0 && isValidConfirmationCode(nextTok[0], false) {
				return cleanConfirmationCode(nextTok[0])
			}
		}
	}

	// 2. Scan flat text in case label and code were split across inline tags.
	for _, m := range reLabeledConfirmation.FindAllStringSubmatch(doc.flatText, -1) {
		if isValidConfirmationCode(m[1], false) {
			return cleanConfirmationCode(m[1])
		}
	}

	// 3. Scan subject for labeled confirmation or parenthetical code like (COU6MM) or (#20090708).
	for _, m := range reLabeledConfirmation.FindAllStringSubmatch(doc.subject, -1) {
		if isValidConfirmationCode(m[1], false) {
			return cleanConfirmationCode(m[1])
		}
	}
	for _, m := range reSubjectParenCode.FindAllStringSubmatch(doc.subject, -1) {
		raw := m[1]
		if strings.HasPrefix(raw, "#") {
			if isValidConfirmationCode(raw, false) {
				return cleanConfirmationCode(raw)
			}
		} else if isValidConfirmationCode(raw, true) {
			return cleanConfirmationCode(raw)
		}
	}

	return ""
}
