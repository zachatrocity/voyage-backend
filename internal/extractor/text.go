package extractor

import (
	"html"
	"regexp"
	"strings"
)

var (
	reStyleBlock  = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	reScriptBlock = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	reHeadBlock   = regexp.MustCompile(`(?is)<head[^>]*>.*?</head>`)
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reRawSpace    = regexp.MustCompile(`[\t\r\n ]+`)
	reBlockTag    = regexp.MustCompile(`(?i)</?(?:br|hr|p|div|tr|li|ul|ol|h[1-6]|td|th|table|thead|tbody|tfoot|section|article|header|footer|blockquote|pre|dt|dd)\b[^>]*>`)
	reAnyTag      = regexp.MustCompile(`<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`[ \t]+`)
)

type normalizedDoc struct {
	subject      string
	from         string
	fromName     string
	fromDomain   string
	textLines    []string
	htmlLines    []string
	lines        []string // primary lines (trimmed before legal footer)
	allLines     []string // all lines including footer
	flatText     string   // space-collapsed body before legal footer
	fullFlatText string   // space-collapsed full body
}

func normalizeDoc(in Input) normalizedDoc {
	doc := normalizedDoc{
		subject:    cleanLine(in.Subject),
		from:       strings.TrimSpace(in.From),
		fromName:   extractFromName(in.From),
		fromDomain: extractFromDomain(in.From),
	}

	doc.textLines = splitPlainLines(in.BodyText)
	doc.htmlLines = htmlToLines(in.BodyHTML)

	// Prefer structured multi-line text first; if BodyText was flattened into a single line
	// (as happens with cleanText during IMAP parsing), put HTML-derived lines first.
	var combined []string
	if len(doc.textLines) > 1 {
		combined = append(combined, doc.textLines...)
		combined = appendUniqueLines(combined, doc.htmlLines)
	} else if len(doc.htmlLines) > 0 {
		combined = append(combined, doc.htmlLines...)
		combined = appendUniqueLines(combined, doc.textLines)
	} else {
		combined = append(combined, doc.textLines...)
	}

	doc.allLines = combined
	doc.lines = trimLegalFooter(combined)

	// Build flat text for cross-line regexes.
	flatParts := make([]string, 0, 2)
	if len(doc.lines) > 0 {
		flatParts = append(flatParts, strings.Join(doc.lines, " "))
	}
	if len(doc.textLines) > 0 {
		joined := strings.Join(trimLegalFooter(doc.textLines), " ")
		if joined != "" && (len(flatParts) == 0 || joined != flatParts[0]) {
			flatParts = append(flatParts, joined)
		}
	}
	doc.flatText = cleanLine(strings.Join(flatParts, " "))
	doc.fullFlatText = cleanLine(strings.Join(doc.allLines, " "))

	return doc
}

func appendUniqueLines(dst []string, src []string) []string {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]struct{}, len(dst))
	for _, l := range dst {
		seen[strings.ToLower(l)] = struct{}{}
	}
	for _, l := range src {
		key := strings.ToLower(l)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		dst = append(dst, l)
	}
	return dst
}

// htmlToLines converts HTML into clean, line-preserving plain text.
// Raw HTML source newlines are collapsed first (matching browser whitespace rules)
// before block/table/line-break tags are converted into real line breaks.
func htmlToLines(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	s := reStyleBlock.ReplaceAllString(raw, " ")
	s = reScriptBlock.ReplaceAllString(s, " ")
	s = reHeadBlock.ReplaceAllString(s, " ")
	s = reHTMLComment.ReplaceAllString(s, " ")
	s = reRawSpace.ReplaceAllString(s, " ")
	s = reBlockTag.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return splitPlainLines(s)
}

func splitPlainLines(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		c := cleanLine(p)
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func cleanLine(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\ufeff", "")
	s = strings.ReplaceAll(s, "\u2022", " | ")
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// trimLegalFooter stops generic extraction at boilerplate legal sections
// (such as "Terms and Conditions") so fine print does not pollute dates or names.
func trimLegalFooter(lines []string) []string {
	for i, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		if lower == "terms and conditions" ||
			lower == "terms & conditions" ||
			strings.HasPrefix(lower, "terms and conditions ") && len(line) > 80 ||
			strings.HasPrefix(lower, "please be advised that in the event any changes") ||
			strings.HasPrefix(lower, "this is a post-only mailing") {
			if i > 0 {
				return lines[:i]
			}
		}
	}
	return lines
}

func extractFromName(from string) string {
	s := strings.TrimSpace(from)
	if idx := strings.Index(s, "<"); idx > 0 {
		name := strings.TrimSpace(s[:idx])
		name = strings.Trim(name, `"'`)
		return strings.TrimSpace(name)
	}
	return ""
}

func extractFromDomain(from string) string {
	s := strings.TrimSpace(from)
	if idx := strings.LastIndex(s, "<"); idx != -1 {
		s = s[idx+1:]
		if end := strings.Index(s, ">"); end != -1 {
			s = s[:end]
		}
	}
	if at := strings.LastIndex(s, "@"); at != -1 {
		return strings.ToLower(strings.TrimSpace(s[at+1:]))
	}
	return ""
}

func domainMatches(senderDomain string, baseDomains ...string) bool {
	for _, base := range baseDomains {
		base = strings.ToLower(strings.TrimSpace(base))
		if base == "" {
			continue
		}
		if senderDomain == base || strings.HasSuffix(senderDomain, "."+base) {
			return true
		}
	}
	return false
}
