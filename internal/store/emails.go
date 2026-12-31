package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type dbQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func normalizeMessageID(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	return strings.TrimSpace(s)
}

func parseStoredDate(dateRFC3339 string, dateUnix int64) time.Time {
	if s := strings.TrimSpace(dateRFC3339); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC()
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UTC()
		}
	}
	if dateUnix != 0 {
		return time.Unix(dateUnix, 0).UTC()
	}
	return time.Time{}
}

// UpsertEmail inserts or updates email metadata and body on message_id conflict,
// preserving existing trip_id and existing tags while inserting any new tags.
func (s *Store) UpsertEmail(ctx context.Context, in EmailInput) error {
	msgID := normalizeMessageID(in.MessageID)
	if msgID == "" {
		return fmt.Errorf("message_id is required")
	}

	threadID := normalizeMessageID(in.ThreadID)
	if threadID == "" {
		threadID = msgID
	}

	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = "other"
	}

	var dateUnix int64
	var dateRFC3339 string
	if !in.Date.IsZero() {
		utc := in.Date.UTC()
		dateUnix = utc.Unix()
		dateRFC3339 = utc.Format(time.RFC3339)
	}

	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert email tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO emails (
			message_id, account_id, folder, uid, thread_id,
			date_unix, date_rfc3339, from_addr, subject,
			body_preview, body_text, body_html, category, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET
			account_id   = excluded.account_id,
			folder       = excluded.folder,
			uid          = excluded.uid,
			thread_id    = excluded.thread_id,
			date_unix    = excluded.date_unix,
			date_rfc3339 = excluded.date_rfc3339,
			from_addr    = excluded.from_addr,
			subject      = excluded.subject,
			body_preview = excluded.body_preview,
			body_text    = excluded.body_text,
			body_html    = excluded.body_html,
			category     = excluded.category
	`,
		msgID, in.AccountID, in.Folder, in.UID, threadID,
		dateUnix, dateRFC3339, in.From, in.Subject,
		in.BodyPreview, in.BodyText, in.BodyHTML, category, now,
	)
	if err != nil {
		return fmt.Errorf("upsert email %q: %w", msgID, err)
	}

	var tripTagID string
	for _, rawTag := range in.Tags {
		tag := strings.TrimSpace(rawTag)
		if tag == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO email_tags (message_id, tag) VALUES (?, ?)`, msgID, tag); err != nil {
			return fmt.Errorf("insert email tag %q: %w", tag, err)
		}
		if strings.HasPrefix(tag, "trip:") && tripTagID == "" {
			tripTagID = strings.TrimPrefix(tag, "trip:")
		}
	}

	// If a trip:<id> tag was supplied and this email does not yet have a trip_id,
	// link emails.trip_id when that trip exists (preserving any existing trip_id).
	if tripTagID != "" {
		var existingTrip sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT trip_id FROM emails WHERE message_id = ?`, msgID).Scan(&existingTrip); err != nil {
			return fmt.Errorf("check existing trip_id: %w", err)
		}
		if !existingTrip.Valid || existingTrip.String == "" {
			var exists int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM trips WHERE id = ?`, tripTagID).Scan(&exists)
			if err == nil {
				if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = ? WHERE message_id = ?`, tripTagID, msgID); err != nil {
					return fmt.Errorf("set trip_id on upsert: %w", err)
				}
			} else if err != sql.ErrNoRows {
				return fmt.Errorf("check trip existence: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert email tx: %w", err)
	}
	return nil
}

// GetEmail retrieves a single email by message ID (normalizing optional angle brackets).
// Returns (nil, nil) if no email matches.
func (s *Store) GetEmail(ctx context.Context, messageID string) (*EmailResult, error) {
	msgID := normalizeMessageID(messageID)
	if msgID == "" {
		return nil, nil
	}
	return getEmailWithQueryer(ctx, s.db, msgID)
}

func getEmailWithQueryer(ctx context.Context, q dbQueryer, msgID string) (*EmailResult, error) {
	var (
		res         EmailResult
		dateUnix    int64
		dateRFC3339 string
		tripID      sql.NullString
	)

	err := q.QueryRowContext(ctx, `
		SELECT message_id, thread_id, date_unix, date_rfc3339, from_addr, subject, body_preview, category, trip_id
		FROM emails
		WHERE message_id = ?
	`, msgID).Scan(
		&res.MessageID,
		&res.ThreadID,
		&dateUnix,
		&dateRFC3339,
		&res.From,
		&res.Subject,
		&res.BodyPreview,
		&res.Category,
		&tripID,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query email %q: %w", msgID, err)
	}

	res.Date = parseStoredDate(dateRFC3339, dateUnix)
	if tripID.Valid {
		res.TripID = tripID.String
	}

	tagsMap, err := loadTagsForMessages(ctx, q, []string{res.MessageID})
	if err != nil {
		return nil, err
	}
	res.Tags = tagsMap[res.MessageID]
	if res.Tags == nil {
		res.Tags = []string{}
	}
	if res.TripID == "" {
		for _, t := range res.Tags {
			if strings.HasPrefix(t, "trip:") {
				res.TripID = strings.TrimPrefix(t, "trip:")
				break
			}
		}
	}

	return &res, nil
}

// GetEmailContent retrieves the full plain-text and HTML body for a message ID.
// Returns (nil, nil) if no email matches.
func (s *Store) GetEmailContent(ctx context.Context, messageID string) (*EmailContentResponse, error) {
	msgID := normalizeMessageID(messageID)
	if msgID == "" {
		return nil, nil
	}

	var resp EmailContentResponse
	err := s.db.QueryRowContext(ctx, `
		SELECT message_id, body_text, body_html
		FROM emails
		WHERE message_id = ?
	`, msgID).Scan(&resp.MessageID, &resp.Body, &resp.HTMLBody)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query email content %q: %w", msgID, err)
	}
	return &resp, nil
}

// TagEmail adds a tag to an email. If tag starts with "trip:", any previous trip:* tags
// are replaced and emails.trip_id is updated if the referenced trip exists.
// Returns (nil, nil) if the email does not exist.
func (s *Store) TagEmail(ctx context.Context, messageID, tag string) (*EmailResult, error) {
	msgID := normalizeMessageID(messageID)
	tag = strings.TrimSpace(tag)
	if msgID == "" {
		return nil, nil
	}
	if tag == "" {
		return nil, fmt.Errorf("tag is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tag email tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM emails WHERE message_id = ?`, msgID).Scan(&exists); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("check email existence: %w", err)
	}

	if strings.HasPrefix(tag, "trip:") {
		tripID := strings.TrimPrefix(tag, "trip:")
		if _, err := tx.ExecContext(ctx, `DELETE FROM email_tags WHERE message_id = ? AND tag LIKE 'trip:%'`, msgID); err != nil {
			return nil, fmt.Errorf("remove prior trip tags: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO email_tags (message_id, tag) VALUES (?, ?)`, msgID, tag); err != nil {
			return nil, fmt.Errorf("insert trip tag: %w", err)
		}

		var tripExists int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM trips WHERE id = ?`, tripID).Scan(&tripExists)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = ? WHERE message_id = ?`, tripID, msgID); err != nil {
				return nil, fmt.Errorf("update email trip_id: %w", err)
			}
		} else if err == sql.ErrNoRows {
			if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = NULL WHERE message_id = ?`, msgID); err != nil {
				return nil, fmt.Errorf("clear email trip_id: %w", err)
			}
		} else {
			return nil, fmt.Errorf("check trip existence: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO email_tags (message_id, tag) VALUES (?, ?)`, msgID, tag); err != nil {
			return nil, fmt.Errorf("insert tag %q: %w", tag, err)
		}
	}

	res, err := getEmailWithQueryer(ctx, tx, msgID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tag email tx: %w", err)
	}
	return res, nil
}

// RemoveTag removes a tag from an email. If the removed tag matches trip:<current_trip_id>,
// emails.trip_id is cleared. Returns (nil, nil) if the email does not exist.
func (s *Store) RemoveTag(ctx context.Context, messageID, tag string) (*EmailResult, error) {
	msgID := normalizeMessageID(messageID)
	tag = strings.TrimSpace(tag)
	if msgID == "" {
		return nil, nil
	}
	if tag == "" {
		return nil, fmt.Errorf("tag is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin remove tag tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var currentTrip sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT trip_id FROM emails WHERE message_id = ?`, msgID).Scan(&currentTrip); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("check email existence: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM email_tags WHERE message_id = ? AND tag = ?`, msgID, tag); err != nil {
		return nil, fmt.Errorf("delete tag %q: %w", tag, err)
	}

	if strings.HasPrefix(tag, "trip:") {
		tripID := strings.TrimPrefix(tag, "trip:")
		if currentTrip.Valid && currentTrip.String == tripID {
			if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = NULL WHERE message_id = ?`, msgID); err != nil {
				return nil, fmt.Errorf("clear email trip_id: %w", err)
			}
		}
	}

	res, err := getEmailWithQueryer(ctx, tx, msgID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit remove tag tx: %w", err)
	}
	return res, nil
}

// AssociateEmailTrip atomically replaces any prior trip:* tags with trip:<tripID>
// and sets emails.trip_id = tripID. Returns (nil, nil) if the email does not exist.
func (s *Store) AssociateEmailTrip(ctx context.Context, messageID, tripID string) (*EmailResult, error) {
	msgID := normalizeMessageID(messageID)
	tripID = strings.TrimSpace(tripID)
	if msgID == "" {
		return nil, nil
	}
	if tripID == "" {
		return nil, fmt.Errorf("trip_id is required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin associate email trip tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM emails WHERE message_id = ?`, msgID).Scan(&exists); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("check email existence: %w", err)
	}

	var tripExists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM trips WHERE id = ?`, tripID).Scan(&tripExists); err == sql.ErrNoRows {
		return nil, fmt.Errorf("trip %q not found", tripID)
	} else if err != nil {
		return nil, fmt.Errorf("check trip existence: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM email_tags WHERE message_id = ? AND tag LIKE 'trip:%'`, msgID); err != nil {
		return nil, fmt.Errorf("remove prior trip tags: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO email_tags (message_id, tag) VALUES (?, ?)`, msgID, "trip:"+tripID); err != nil {
		return nil, fmt.Errorf("insert trip tag: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = ? WHERE message_id = ?`, tripID, msgID); err != nil {
		return nil, fmt.Errorf("update email trip_id: %w", err)
	}

	res, err := getEmailWithQueryer(ctx, tx, msgID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit associate email trip tx: %w", err)
	}
	return res, nil
}

// ListTravelEmails returns emails classified into any non-empty, non-"other" travel category,
// ordered newest first.
func (s *Store) ListTravelEmails(ctx context.Context, limit int) (*SearchResults, error) {
	if limit <= 0 {
		limit = 50
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM emails WHERE category != '' AND category != 'other'
	`).Scan(&total); err != nil {
		return nil, fmt.Errorf("count travel emails: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, thread_id, date_unix, date_rfc3339, from_addr, subject, body_preview, category, trip_id
		FROM emails
		WHERE category != '' AND category != 'other'
		ORDER BY date_unix DESC, rowid DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list travel emails: %w", err)
	}

	results, err := collectEmailRows(ctx, s.db, rows)
	if err != nil {
		return nil, err
	}

	return &SearchResults{
		Query:   "travel",
		Count:   total,
		Results: results,
	}, nil
}

// ReclassifyAll recomputes the category for all stored emails inside a single transaction
// and returns the number of emails whose category changed.
func (s *Store) ReclassifyAll(ctx context.Context, fn func(subject, from string) string) (int, error) {
	if fn == nil {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin reclassify tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT message_id, subject, from_addr, category FROM emails`)
	if err != nil {
		return 0, fmt.Errorf("query emails for reclassify: %w", err)
	}

	type rowItem struct {
		messageID string
		subject   string
		from      string
		category  string
	}
	var items []rowItem
	for rows.Next() {
		var item rowItem
		if err := rows.Scan(&item.messageID, &item.subject, &item.from, &item.category); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan email for reclassify: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate emails for reclassify: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close reclassify rows: %w", err)
	}

	updated := 0
	stmt, err := tx.PrepareContext(ctx, `UPDATE emails SET category = ? WHERE message_id = ?`)
	if err != nil {
		return 0, fmt.Errorf("prepare reclassify update: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, item := range items {
		newCat := strings.TrimSpace(fn(item.subject, item.from))
		if newCat == "" {
			newCat = "other"
		}
		if newCat == item.category {
			continue
		}
		if _, err := stmt.ExecContext(ctx, newCat, item.messageID); err != nil {
			return 0, fmt.Errorf("update category for %q: %w", item.messageID, err)
		}
		updated++
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit reclassify tx: %w", err)
	}
	return updated, nil
}

// CountEmails returns the total number of stored emails.
func (s *Store) CountEmails(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM emails`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count emails: %w", err)
	}
	return count, nil
}

func collectEmailRows(ctx context.Context, q dbQueryer, rows *sql.Rows) ([]EmailResult, error) {
	results := []EmailResult{}
	msgIDs := []string{}

	for rows.Next() {
		var (
			item        EmailResult
			dateUnix    int64
			dateRFC3339 string
			tripID      sql.NullString
		)
		if err := rows.Scan(
			&item.MessageID,
			&item.ThreadID,
			&dateUnix,
			&dateRFC3339,
			&item.From,
			&item.Subject,
			&item.BodyPreview,
			&item.Category,
			&tripID,
		); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan email row: %w", err)
		}
		item.Date = parseStoredDate(dateRFC3339, dateUnix)
		item.Tags = []string{}
		if tripID.Valid {
			item.TripID = tripID.String
		}
		results = append(results, item)
		msgIDs = append(msgIDs, item.MessageID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate email rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close email rows: %w", err)
	}

	if len(msgIDs) == 0 {
		return results, nil
	}

	tagsMap, err := loadTagsForMessages(ctx, q, msgIDs)
	if err != nil {
		return nil, err
	}

	for i := range results {
		if tags, ok := tagsMap[results[i].MessageID]; ok && tags != nil {
			results[i].Tags = tags
		}
		if results[i].TripID == "" {
			for _, t := range results[i].Tags {
				if strings.HasPrefix(t, "trip:") {
					results[i].TripID = strings.TrimPrefix(t, "trip:")
					break
				}
			}
		}
	}

	return results, nil
}

func loadTagsForMessages(ctx context.Context, q dbQueryer, messageIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(messageIDs))
	if len(messageIDs) == 0 {
		return out, nil
	}

	// Chunk to stay safely below SQLite's parameter limit.
	const chunkSize = 500
	for start := 0; start < len(messageIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(messageIDs) {
			end = len(messageIDs)
		}
		chunk := messageIDs[start:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}

		query := fmt.Sprintf(
			`SELECT message_id, tag FROM email_tags WHERE message_id IN (%s) ORDER BY tag ASC`,
			strings.Join(placeholders, ","),
		)
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("load tags: %w", err)
		}
		for rows.Next() {
			var msgID, tag string
			if err := rows.Scan(&msgID, &tag); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan email tag: %w", err)
			}
			out[msgID] = append(out[msgID], tag)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate email tags: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close email tags rows: %w", err)
		}
	}

	return out, nil
}
