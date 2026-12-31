package email

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/text/encoding/ianaindex"
)

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// ParsedMessage holds normalized headers and extracted bodies from an RFC822 message.
type ParsedMessage struct {
	MessageID   string
	ThreadID    string
	Date        time.Time
	From        string
	Subject     string
	BodyPreview string
	BodyText    string
	BodyHTML    string
}

// ParseRawMessage parses an RFC822 email payload in memory.
func ParseRawMessage(raw []byte, previewLen int) ParsedMessage {
	if previewLen <= 0 {
		previewLen = 300
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		text := cleanText(string(raw))
		return ParsedMessage{
			BodyPreview: truncate(text, previewLen),
			BodyText:    text,
		}
	}

	msgID := NormalizeMessageID(msg.Header.Get("Message-ID"))
	threadID := deriveThreadID(msg.Header, msgID)
	from := decodeHeader(msg.Header.Get("From"))
	subject := decodeHeader(msg.Header.Get("Subject"))

	var date time.Time
	if rawDate := strings.TrimSpace(msg.Header.Get("Date")); rawDate != "" {
		if parsed, err := mail.ParseDate(rawDate); err == nil {
			date = parsed.UTC()
		}
	}

	htmlBody, plainBody := extractBodiesFromMessage(msg)

	bodyText := plainBody
	if strings.TrimSpace(bodyText) == "" && strings.TrimSpace(htmlBody) != "" {
		bodyText = stripHTML(htmlBody)
	}
	bodyText = cleanText(bodyText)

	var sanitizedHTML string
	if strings.TrimSpace(htmlBody) != "" {
		sanitizedHTML = sanitizeHTML(htmlBody)
	} else if strings.TrimSpace(plainBody) != "" {
		sanitizedHTML = plainTextToHTML(cleanText(plainBody))
	}

	return ParsedMessage{
		MessageID:   msgID,
		ThreadID:    threadID,
		Date:        date,
		From:        from,
		Subject:     subject,
		BodyPreview: truncate(bodyText, previewLen),
		BodyText:    bodyText,
		BodyHTML:    sanitizedHTML,
	}
}

// NormalizeMessageID strips surrounding angle brackets and whitespace from a Message-ID.
func NormalizeMessageID(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	return strings.TrimSpace(s)
}

func deriveThreadID(h mail.Header, fallbackMsgID string) string {
	if refs := strings.Fields(h.Get("References")); len(refs) > 0 {
		if root := NormalizeMessageID(refs[0]); root != "" {
			return root
		}
	}
	if inReplyTo := NormalizeMessageID(h.Get("In-Reply-To")); inReplyTo != "" {
		return inReplyTo
	}
	return fallbackMsgID
}

func decodeHeader(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	dec := &mime.WordDecoder{
		CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
			enc, err := ianaindex.MIME.Encoding(charset)
			if err != nil || enc == nil {
				return input, nil
			}
			return enc.NewDecoder().Reader(input), nil
		},
	}
	decoded, err := dec.DecodeHeader(val)
	if err != nil {
		return val
	}
	return strings.TrimSpace(decoded)
}

// ExtractBodyPreview reads the .eml file at filename, parses MIME,
// extracts plain text (fallback to HTML with tags stripped), truncates to maxLen chars.
// Returns empty string (not error) if parsing fails.
func ExtractBodyPreview(filename string, maxLen int) string {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return ""
	}
	return ParseRawMessage(raw, maxLen).BodyPreview
}

// ExtractBodyFull reads the .eml file and returns the full normalized body text.
// Returns empty string (not error) if parsing fails.
func ExtractBodyFull(filename string) string {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return ""
	}
	return ParseRawMessage(raw, 300).BodyText
}

// ExtractBodyHTML reads the .eml file and returns sanitized HTML suitable for rendering.
// Returns empty string if no HTML content is available.
func ExtractBodyHTML(filename string) string {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return ""
	}
	return ParseRawMessage(raw, 300).BodyHTML
}

func extractBodiesFromMessage(msg *mail.Message) (htmlBody string, plainBody string) {
	contentType := msg.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain"
	}

	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		body, _ := io.ReadAll(msg.Body)
		return "", string(body)
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		return extractMultipartBodies(msg.Body, params["boundary"])
	}

	decoded := decodeBody(msg.Body, msg.Header.Get("Content-Transfer-Encoding"), params["charset"])
	if strings.HasPrefix(mediaType, "text/html") {
		return decoded, ""
	}
	return "", decoded
}

func extractMultipartBodies(r io.Reader, boundary string) (htmlText string, plainText string) {
	if boundary == "" {
		return "", ""
	}

	mr := multipart.NewReader(r, boundary)

	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}

		// Skip attachments so we don't accidentally pull attached text/html files.
		if disp := strings.ToLower(part.Header.Get("Content-Disposition")); strings.HasPrefix(strings.TrimSpace(disp), "attachment") {
			continue
		}

		ct := part.Header.Get("Content-Type")
		if ct == "" {
			ct = "text/plain"
		}
		mediaType, params, err := mime.ParseMediaType(ct)
		if err != nil {
			continue
		}

		if strings.HasPrefix(mediaType, "multipart/") {
			nestedHTML, nestedPlain := extractMultipartBodies(part, params["boundary"])
			if htmlText == "" && nestedHTML != "" {
				htmlText = nestedHTML
			}
			if plainText == "" && nestedPlain != "" {
				plainText = nestedPlain
			}
			continue
		}

		decoded := decodeBody(part, part.Header.Get("Content-Transfer-Encoding"), params["charset"])

		if mediaType == "text/plain" && plainText == "" {
			plainText = decoded
		} else if mediaType == "text/html" && htmlText == "" {
			htmlText = decoded
		}
	}

	return htmlText, plainText
}

func decodeBody(r io.Reader, encoding string, charset string) string {
	var reader io.Reader = r
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		reader = quotedprintable.NewReader(r)
	}

	if cs := strings.TrimSpace(charset); cs != "" && !strings.EqualFold(cs, "utf-8") && !strings.EqualFold(cs, "us-ascii") {
		if enc, err := ianaindex.MIME.Encoding(cs); err == nil && enc != nil {
			reader = enc.NewDecoder().Reader(reader)
		}
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		return ""
	}
	return string(data)
}

func stripHTML(s string) string {
	// Remove style and script blocks
	reStyle := regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	s = reStyle.ReplaceAllString(s, "")
	reScript := regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	s = reScript.ReplaceAllString(s, "")
	// Remove tags
	s = htmlTagRe.ReplaceAllString(s, " ")
	// Decode HTML entities
	s = html.UnescapeString(s)
	return s
}

func cleanText(s string) string {
	// Collapse whitespace
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func sanitizeHTML(s string) string {
	policy := bluemonday.UGCPolicy()
	policy.AllowElements("table", "thead", "tbody", "tfoot", "tr", "th", "td", "img")
	policy.AllowAttrs("href").OnElements("a")
	policy.AllowAttrs("src", "alt", "title").OnElements("img")
	return policy.Sanitize(s)
}

func plainTextToHTML(s string) string {
	escaped := html.EscapeString(s)
	escaped = strings.ReplaceAll(escaped, "\n", "<br>")
	return "<div>" + escaped + "</div>"
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return fmt.Sprintf("%s...", string(runes[:maxLen]))
}
