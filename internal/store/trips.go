package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zachatrocity/voyage/internal/trips"
)

// CreateTrip creates a new trip using a slugified ID derived from name.
// Returns an error containing "invalid trip name" if the slug is empty, or
// "already exists" if a trip with that ID already exists.
func (s *Store) CreateTrip(ctx context.Context, name, dateRange string) (*TripRecord, error) {
	trimmedName := strings.TrimSpace(name)
	id := trips.Slugify(trimmedName)
	if id == "" {
		return nil, fmt.Errorf("invalid trip name: %q", name)
	}

	createdAt := time.Now().UTC().Truncate(time.Second)
	createdStr := createdAt.Format(time.RFC3339)
	trimmedDateRange := strings.TrimSpace(dateRange)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO trips (id, name, date_range, created_at)
		VALUES (?, ?, ?, ?)
	`, id, trimmedName, trimmedDateRange, createdStr)
	if err != nil {
		lowerErr := strings.ToLower(err.Error())
		if strings.Contains(lowerErr, "unique") || strings.Contains(lowerErr, "primary key") || strings.Contains(lowerErr, "constraint") {
			return nil, fmt.Errorf("trip %q already exists", id)
		}
		return nil, fmt.Errorf("create trip %q: %w", id, err)
	}

	return &TripRecord{
		ID:             id,
		Name:           trimmedName,
		DateRange:      trimmedDateRange,
		EmailCount:     0,
		ConfirmedCount: 0,
		CreatedAt:      createdAt,
	}, nil
}

// ListTrips returns all trips with live email counts computed in a single SQL query.
func (s *Store) ListTrips(ctx context.Context) ([]*TripRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			t.id,
			t.name,
			t.date_range,
			t.created_at,
			(
				SELECT COUNT(DISTINCT e.message_id)
				FROM emails e
				LEFT JOIN email_tags et ON et.message_id = e.message_id AND et.tag = 'trip:' || t.id
				WHERE e.trip_id = t.id OR et.tag IS NOT NULL
			) AS email_count
		FROM trips t
		ORDER BY t.created_at ASC, t.id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list trips: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []*TripRecord{}
	for rows.Next() {
		var (
			rec        TripRecord
			createdStr string
			emailCount int
		)
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.DateRange, &createdStr, &emailCount); err != nil {
			return nil, fmt.Errorf("scan trip: %w", err)
		}
		rec.CreatedAt = parseStoredDate(createdStr, 0)
		rec.EmailCount = emailCount
		rec.ConfirmedCount = emailCount
		out = append(out, &rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate trips: %w", err)
	}
	return out, nil
}

// GetTrip returns a single trip by ID with its live email counts.
// Returns an error containing "not found" if the trip does not exist.
func (s *Store) GetTrip(ctx context.Context, id string) (*TripRecord, error) {
	id = strings.TrimSpace(id)
	var (
		rec        TripRecord
		createdStr string
		emailCount int
	)

	err := s.db.QueryRowContext(ctx, `
		SELECT
			t.id,
			t.name,
			t.date_range,
			t.created_at,
			(
				SELECT COUNT(DISTINCT e.message_id)
				FROM emails e
				LEFT JOIN email_tags et ON et.message_id = e.message_id AND et.tag = 'trip:' || t.id
				WHERE e.trip_id = t.id OR et.tag IS NOT NULL
			) AS email_count
		FROM trips t
		WHERE t.id = ?
	`, id).Scan(&rec.ID, &rec.Name, &rec.DateRange, &createdStr, &emailCount)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("trip %q not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("get trip %q: %w", id, err)
	}

	rec.CreatedAt = parseStoredDate(createdStr, 0)
	rec.EmailCount = emailCount
	rec.ConfirmedCount = emailCount
	return &rec, nil
}

// DeleteTrip removes trip:<id> tags, clears emails.trip_id, and deletes the trip
// in a single transaction. Returns an error containing "not found" if no trip existed.
func (s *Store) DeleteTrip(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete trip tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM email_tags WHERE tag = ?`, "trip:"+id); err != nil {
		return fmt.Errorf("delete trip tags for %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE emails SET trip_id = NULL WHERE trip_id = ?`, id); err != nil {
		return fmt.Errorf("clear email trip_id for %q: %w", id, err)
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM trips WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete trip %q: %w", id, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted trip rows: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("trip %q not found", id)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete trip tx: %w", err)
	}
	return nil
}

// ListTripEmails returns all emails associated with tripID via emails.trip_id or
// email_tags (tag = 'trip:<tripID>'), sorted oldest first.
func (s *Store) ListTripEmails(ctx context.Context, tripID string) ([]EmailResult, error) {
	tripID = strings.TrimSpace(tripID)

	rows, err := s.db.QueryContext(ctx, `
		SELECT e.message_id, e.thread_id, e.date_unix, e.date_rfc3339, e.from_addr, e.subject, e.body_preview, e.category, e.trip_id
		FROM emails e
		WHERE e.trip_id = ?
		   OR EXISTS (
		       SELECT 1 FROM email_tags et
		       WHERE et.message_id = e.message_id AND et.tag = ?
		   )
		ORDER BY e.date_unix ASC, e.rowid ASC
	`, tripID, "trip:"+tripID)
	if err != nil {
		return nil, fmt.Errorf("list trip emails for %q: %w", tripID, err)
	}

	return collectEmailRows(ctx, s.db, rows)
}

// ListTripEmailsFull returns all emails associated with tripID including their full
// body_text and body_html for on-read structured travel extraction.
func (s *Store) ListTripEmailsFull(ctx context.Context, tripID string) ([]EmailFull, error) {
	tripID = strings.TrimSpace(tripID)

	rows, err := s.db.QueryContext(ctx, `
		SELECT e.message_id, e.thread_id, e.date_unix, e.date_rfc3339, e.from_addr, e.subject, e.body_preview, e.category, e.trip_id, e.body_text, e.body_html
		FROM emails e
		WHERE e.trip_id = ?
		   OR EXISTS (
		       SELECT 1 FROM email_tags et
		       WHERE et.message_id = e.message_id AND et.tag = ?
		   )
		ORDER BY e.date_unix ASC, e.rowid ASC
	`, tripID, "trip:"+tripID)
	if err != nil {
		return nil, fmt.Errorf("list full trip emails for %q: %w", tripID, err)
	}

	results := []EmailFull{}
	msgIDs := []string{}

	for rows.Next() {
		var (
			item        EmailFull
			dateUnix    int64
			dateRFC3339 string
			tripIDCol   sql.NullString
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
			&tripIDCol,
			&item.BodyText,
			&item.BodyHTML,
		); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan full trip email row: %w", err)
		}
		item.Date = parseStoredDate(dateRFC3339, dateUnix)
		item.Tags = []string{}
		if tripIDCol.Valid {
			item.TripID = tripIDCol.String
		}
		results = append(results, item)
		msgIDs = append(msgIDs, item.MessageID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate full trip email rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close full trip email rows: %w", err)
	}

	if len(msgIDs) == 0 {
		return results, nil
	}

	tagsMap, err := loadTagsForMessages(ctx, s.db, msgIDs)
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
