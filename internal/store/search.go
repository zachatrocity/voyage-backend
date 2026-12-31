package store

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// SearchEmails queries emails using SQLite FTS5 and structured field filters.
// Supported syntax:
//   - "" or "*" (all emails)
//   - tag:<value>, from:<value>, subject:<value>, category:<value>, trip:<value>
//   - Boolean AND / OR operators and parentheses
//   - Quoted phrases and hyphenated terms (e.g., e-ticket, check-in, DL-442)
//
// If an FTS5 query fails to parse on unusual punctuation, SearchEmails falls back
// automatically to a LIKE-based search.
func (s *Store) SearchEmails(ctx context.Context, query string, limit int, sortType SortType) (*SearchResults, error) {
	if limit <= 0 {
		limit = 50
	}

	orderClause := "ORDER BY e.date_unix DESC, e.rowid DESC"
	if sortType == SortOldestFirst {
		orderClause = "ORDER BY e.date_unix ASC, e.rowid ASC"
	}

	trimmed := strings.TrimSpace(query)
	if trimmed == "" || trimmed == "*" {
		return s.executeSearch(ctx, query, "", nil, orderClause, limit)
	}

	ast := parseSearchQuery(trimmed)
	if ast == nil {
		whereSQL, args := compileFallbackLike(trimmed)
		return s.executeSearch(ctx, query, whereSQL, args, orderClause, limit)
	}

	whereSQL, args, usedFTS := compileQueryNode(ast, true)
	res, err := s.executeSearch(ctx, query, whereSQL, args, orderClause, limit)
	if err != nil && usedFTS {
		fallbackWhere, fallbackArgs, _ := compileQueryNode(ast, false)
		return s.executeSearch(ctx, query, fallbackWhere, fallbackArgs, orderClause, limit)
	}
	return res, err
}

func (s *Store) executeSearch(
	ctx context.Context,
	originalQuery string,
	whereSQL string,
	args []any,
	orderClause string,
	limit int,
) (*SearchResults, error) {
	whereClause := ""
	if strings.TrimSpace(whereSQL) != "" {
		whereClause = "WHERE " + whereSQL
	}

	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM emails e %s", whereClause)
	var total int
	if err := s.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count search emails: %w", err)
	}

	selectSQL := fmt.Sprintf(`
		SELECT e.message_id, e.thread_id, e.date_unix, e.date_rfc3339, e.from_addr, e.subject, e.body_preview, e.category, e.trip_id
		FROM emails e
		%s
		%s
		LIMIT ?
	`, whereClause, orderClause)

	selectArgs := make([]any, 0, len(args)+1)
	selectArgs = append(selectArgs, args...)
	selectArgs = append(selectArgs, limit)

	rows, err := s.db.QueryContext(ctx, selectSQL, selectArgs...)
	if err != nil {
		return nil, fmt.Errorf("search emails: %w", err)
	}

	results, err := collectEmailRows(ctx, s.db, rows)
	if err != nil {
		return nil, err
	}

	return &SearchResults{
		Query:   originalQuery,
		Count:   total,
		Results: results,
	}, nil
}

// --- Query lexer & recursive-descent parser ---

type tokenKind int

const (
	tokTerm tokenKind = iota
	tokAND
	tokOR
	tokLParen
	tokRParen
)

type queryToken struct {
	kind   tokenKind
	field  string
	value  string
	quoted bool
}

var supportedFields = map[string]bool{
	"tag":      true,
	"from":     true,
	"subject":  true,
	"category": true,
	"trip":     true,
}

func tokenizeQuery(input string) []queryToken {
	var tokens []queryToken
	n := len(input)
	i := 0

	readQuoted := func() string {
		// assumes input[i] == '"'
		i++ // skip opening quote
		var sb strings.Builder
		for i < n {
			ch := input[i]
			if ch == '\\' && i+1 < n && input[i+1] == '"' {
				sb.WriteByte('"')
				i += 2
				continue
			}
			if ch == '"' {
				if i+1 < n && input[i+1] == '"' {
					sb.WriteByte('"')
					i += 2
					continue
				}
				i++ // skip closing quote
				break
			}
			sb.WriteByte(ch)
			i++
		}
		return sb.String()
	}

	for i < n {
		// Skip whitespace.
		for i < n && unicode.IsSpace(rune(input[i])) {
			i++
		}
		if i >= n {
			break
		}

		switch input[i] {
		case '(':
			tokens = append(tokens, queryToken{kind: tokLParen})
			i++
			continue
		case ')':
			tokens = append(tokens, queryToken{kind: tokRParen})
			i++
			continue
		case '"':
			val := readQuoted()
			if strings.TrimSpace(val) != "" {
				tokens = append(tokens, queryToken{kind: tokTerm, value: val, quoted: true})
			}
			continue
		}

		// Read an unquoted token or field:value token.
		start := i
		for i < n && !unicode.IsSpace(rune(input[i])) && input[i] != '(' && input[i] != ')' {
			if input[i] == ':' {
				candidateField := strings.ToLower(input[start:i])
				if supportedFields[candidateField] {
					i++ // skip ':'
					var val string
					quoted := false
					if i < n && input[i] == '"' {
						quoted = true
						val = readQuoted()
					} else {
						valStart := i
						for i < n && !unicode.IsSpace(rune(input[i])) && input[i] != '(' && input[i] != ')' {
							i++
						}
						val = input[valStart:i]
					}
					if val != "" {
						tokens = append(tokens, queryToken{
							kind:   tokTerm,
							field:  candidateField,
							value:  val,
							quoted: quoted,
						})
					}
					goto nextToken
				}
			}
			i++
		}

		{
			word := input[start:i]
			switch word {
			case "AND":
				tokens = append(tokens, queryToken{kind: tokAND})
			case "OR":
				tokens = append(tokens, queryToken{kind: tokOR})
			default:
				if word != "" {
					tokens = append(tokens, queryToken{kind: tokTerm, value: word})
				}
			}
		}

	nextToken:
	}

	return tokens
}

type queryNode interface {
	queryNode()
}

type andNode struct {
	children []queryNode
}

func (andNode) queryNode() {}

type orNode struct {
	children []queryNode
}

func (orNode) queryNode() {}

type fieldNode struct {
	field string
	value string
}

func (fieldNode) queryNode() {}

type textNode struct {
	value  string
	quoted bool
}

func (textNode) queryNode() {}

type queryParser struct {
	tokens []queryToken
	pos    int
}

func parseSearchQuery(input string) queryNode {
	tokens := tokenizeQuery(input)
	if len(tokens) == 0 {
		return nil
	}
	p := &queryParser{tokens: tokens}
	node := p.parseOr()
	// Consume any stray trailing tokens (e.g., unmatched ')').
	for p.pos < len(p.tokens) {
		p.pos++
		if extra := p.parseOr(); extra != nil {
			if node == nil {
				node = extra
			} else {
				node = andNode{children: []queryNode{node, extra}}
			}
		}
	}
	return node
}

func (p *queryParser) parseOr() queryNode {
	left := p.parseAnd()
	var children []queryNode
	if left != nil {
		children = append(children, left)
	}
	for p.pos < len(p.tokens) && p.tokens[p.pos].kind == tokOR {
		p.pos++
		right := p.parseAnd()
		if right != nil {
			children = append(children, right)
		}
	}
	switch len(children) {
	case 0:
		return nil
	case 1:
		return children[0]
	default:
		return orNode{children: children}
	}
}

func (p *queryParser) parseAnd() queryNode {
	var children []queryNode
	for p.pos < len(p.tokens) {
		tok := p.tokens[p.pos]
		if tok.kind == tokOR || tok.kind == tokRParen {
			break
		}
		if tok.kind == tokAND {
			p.pos++
			continue
		}
		item := p.parsePrimary()
		if item != nil {
			children = append(children, item)
		}
	}
	switch len(children) {
	case 0:
		return nil
	case 1:
		return children[0]
	default:
		return andNode{children: children}
	}
}

func (p *queryParser) parsePrimary() queryNode {
	if p.pos >= len(p.tokens) {
		return nil
	}
	tok := p.tokens[p.pos]
	switch tok.kind {
	case tokLParen:
		p.pos++
		inner := p.parseOr()
		if p.pos < len(p.tokens) && p.tokens[p.pos].kind == tokRParen {
			p.pos++
		}
		return inner
	case tokTerm:
		p.pos++
		if tok.field != "" {
			return fieldNode{field: tok.field, value: tok.value}
		}
		return textNode{value: tok.value, quoted: tok.quoted}
	default:
		p.pos++
		return nil
	}
}

// --- SQL & FTS5 compilation ---

func compileQueryNode(node queryNode, useFTS bool) (string, []any, bool) {
	if useFTS && isPureFTS(node) {
		ftsExpr := renderFTS(node)
		return "e.rowid IN (SELECT rowid FROM emails_fts WHERE emails_fts MATCH ?)", []any{ftsExpr}, true
	}

	switch n := node.(type) {
	case andNode:
		parts := make([]string, 0, len(n.children))
		var args []any
		usedFTS := false
		for _, child := range n.children {
			sqlPart, childArgs, childFTS := compileQueryNode(child, useFTS)
			if sqlPart == "" {
				continue
			}
			parts = append(parts, sqlPart)
			args = append(args, childArgs...)
			usedFTS = usedFTS || childFTS
		}
		if len(parts) == 0 {
			return "1=1", nil, false
		}
		if len(parts) == 1 {
			return parts[0], args, usedFTS
		}
		return "(" + strings.Join(parts, " AND ") + ")", args, usedFTS

	case orNode:
		parts := make([]string, 0, len(n.children))
		var args []any
		usedFTS := false
		for _, child := range n.children {
			sqlPart, childArgs, childFTS := compileQueryNode(child, useFTS)
			if sqlPart == "" {
				continue
			}
			parts = append(parts, sqlPart)
			args = append(args, childArgs...)
			usedFTS = usedFTS || childFTS
		}
		if len(parts) == 0 {
			return "1=1", nil, false
		}
		if len(parts) == 1 {
			return parts[0], args, usedFTS
		}
		return "(" + strings.Join(parts, " OR ") + ")", args, usedFTS

	case fieldNode:
		sqlPart, args := compileFieldNode(n)
		return sqlPart, args, false

	case textNode:
		if !n.quoted && n.value == "*" {
			return "1=1", nil, false
		}
		if useFTS && hasAlnum(n.value) {
			ftsExpr := quoteFTSTerm(n.value, n.quoted)
			return "e.rowid IN (SELECT rowid FROM emails_fts WHERE emails_fts MATCH ?)", []any{ftsExpr}, true
		}
		sqlPart, args := compileFallbackLike(n.value)
		return sqlPart, args, false
	}

	return "1=1", nil, false
}

func isPureFTS(node queryNode) bool {
	switch n := node.(type) {
	case textNode:
		if !n.quoted && n.value == "*" {
			return false
		}
		return hasAlnum(n.value)
	case andNode:
		if len(n.children) == 0 {
			return false
		}
		for _, c := range n.children {
			if !isPureFTS(c) {
				return false
			}
		}
		return true
	case orNode:
		if len(n.children) == 0 {
			return false
		}
		for _, c := range n.children {
			if !isPureFTS(c) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func renderFTS(node queryNode) string {
	switch n := node.(type) {
	case textNode:
		return quoteFTSTerm(n.value, n.quoted)
	case andNode:
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			parts[i] = renderFTS(c)
		}
		if len(parts) == 1 {
			return parts[0]
		}
		return "(" + strings.Join(parts, " AND ") + ")"
	case orNode:
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			parts[i] = renderFTS(c)
		}
		if len(parts) == 1 {
			return parts[0]
		}
		return "(" + strings.Join(parts, " OR ") + ")"
	default:
		return `""`
	}
}

func quoteFTSTerm(val string, quoted bool) string {
	if !quoted && strings.HasSuffix(val, "*") {
		base := strings.TrimSuffix(val, "*")
		if hasAlnum(base) {
			escaped := strings.ReplaceAll(base, `"`, `""`)
			return `"` + escaped + `"*`
		}
	}
	escaped := strings.ReplaceAll(val, `"`, `""`)
	return `"` + escaped + `"`
}

func hasAlnum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func compileFieldNode(n fieldNode) (string, []any) {
	switch n.field {
	case "tag":
		if strings.HasPrefix(strings.ToLower(n.value), "trip:") {
			tripID := n.value[len("trip:"):]
			return `(EXISTS (SELECT 1 FROM email_tags et WHERE et.message_id = e.message_id AND lower(et.tag) = lower(?)) OR lower(COALESCE(e.trip_id, '')) = lower(?))`,
				[]any{n.value, tripID}
		}
		return `EXISTS (SELECT 1 FROM email_tags et WHERE et.message_id = e.message_id AND lower(et.tag) = lower(?))`,
			[]any{n.value}

	case "trip":
		return `(lower(COALESCE(e.trip_id, '')) = lower(?) OR EXISTS (SELECT 1 FROM email_tags et WHERE et.message_id = e.message_id AND lower(et.tag) = lower(?)))`,
			[]any{n.value, "trip:" + n.value}

	case "category":
		return `lower(e.category) = lower(?)`, []any{n.value}

	case "from":
		pattern := "%" + escapeLike(strings.ToLower(n.value)) + "%"
		return `lower(e.from_addr) LIKE ? ESCAPE '\'`, []any{pattern}

	case "subject":
		pattern := "%" + escapeLike(strings.ToLower(n.value)) + "%"
		return `lower(e.subject) LIKE ? ESCAPE '\'`, []any{pattern}

	default:
		return compileFallbackLike(n.value)
	}
}

func compileFallbackLike(term string) (string, []any) {
	pattern := "%" + escapeLike(strings.ToLower(term)) + "%"
	return `(lower(e.subject) LIKE ? ESCAPE '\' OR lower(e.from_addr) LIKE ? ESCAPE '\' OR lower(e.body_text) LIKE ? ESCAPE '\')`,
		[]any{pattern, pattern, pattern}
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
