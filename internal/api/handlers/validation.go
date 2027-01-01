package handlers

import (
	"net/url"
	"strings"
)

// decodePathParam URL-unescapes a path parameter so both raw values
// (e.g. "trip:2026-cruise") and percent-encoded ones (e.g. "trip%3A2026-cruise") work.
func decodePathParam(raw string) string {
	if decoded, err := url.PathUnescape(raw); err == nil {
		return decoded
	}
	return raw
}

// decodeMessageIDParam URL-unescapes a message ID path parameter so both raw message IDs
// (e.g. "abc+1@mail.gmail.com") and percent-encoded ones (e.g. "abc%2B1%40mail.gmail.com") work.
func decodeMessageIDParam(raw string) string {
	return decodePathParam(raw)
}

// isLikelyMessageID performs lightweight validation for message-id-like values.
// Voyage stores message IDs without angle brackets, so we accept either style
// as long as they contain an @ and no whitespace.
func isLikelyMessageID(messageID string) bool {
	id := strings.TrimSpace(messageID)
	if id == "" {
		return false
	}
	if strings.ContainsAny(id, " \t\n\r") {
		return false
	}
	return strings.Contains(id, "@")
}
