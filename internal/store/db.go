package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Store provides persistent SQLite + FTS5 storage for emails, trips, tags, and sync state.
type Store struct {
	db *sql.DB
}

var migrations = []string{
	`CREATE TABLE IF NOT EXISTS trips (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		date_range TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS emails (
		rowid INTEGER PRIMARY KEY AUTOINCREMENT,
		message_id TEXT NOT NULL UNIQUE,
		account_id TEXT NOT NULL DEFAULT '',
		folder TEXT NOT NULL DEFAULT '',
		uid INTEGER NOT NULL DEFAULT 0,
		thread_id TEXT NOT NULL DEFAULT '',
		date_unix INTEGER NOT NULL DEFAULT 0,
		date_rfc3339 TEXT NOT NULL DEFAULT '',
		from_addr TEXT NOT NULL DEFAULT '',
		subject TEXT NOT NULL DEFAULT '',
		body_preview TEXT NOT NULL DEFAULT '',
		body_text TEXT NOT NULL DEFAULT '',
		body_html TEXT NOT NULL DEFAULT '',
		category TEXT NOT NULL DEFAULT 'other',
		trip_id TEXT REFERENCES trips(id) ON DELETE SET NULL,
		created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS email_tags (
		message_id TEXT NOT NULL REFERENCES emails(message_id) ON DELETE CASCADE,
		tag TEXT NOT NULL,
		PRIMARY KEY (message_id, tag)
	)`,
	`CREATE VIRTUAL TABLE IF NOT EXISTS emails_fts USING fts5(
		subject,
		from_addr,
		body_text,
		content='emails',
		content_rowid='rowid'
	)`,
	`CREATE TRIGGER IF NOT EXISTS emails_ai AFTER INSERT ON emails BEGIN
		INSERT INTO emails_fts(rowid, subject, from_addr, body_text)
		VALUES (new.rowid, new.subject, new.from_addr, new.body_text);
	END`,
	`CREATE TRIGGER IF NOT EXISTS emails_ad AFTER DELETE ON emails BEGIN
		INSERT INTO emails_fts(emails_fts, rowid, subject, from_addr, body_text)
		VALUES ('delete', old.rowid, old.subject, old.from_addr, old.body_text);
	END`,
	`CREATE TRIGGER IF NOT EXISTS emails_au AFTER UPDATE OF subject, from_addr, body_text ON emails BEGIN
		INSERT INTO emails_fts(emails_fts, rowid, subject, from_addr, body_text)
		VALUES ('delete', old.rowid, old.subject, old.from_addr, old.body_text);
		INSERT INTO emails_fts(rowid, subject, from_addr, body_text)
		VALUES (new.rowid, new.subject, new.from_addr, new.body_text);
	END`,
	`CREATE TABLE IF NOT EXISTS sync_state (
		account_id TEXT NOT NULL,
		folder TEXT NOT NULL,
		uid_validity INTEGER NOT NULL DEFAULT 0,
		last_uid INTEGER NOT NULL DEFAULT 0,
		last_sync_at TEXT,
		last_error TEXT NOT NULL DEFAULT '',
		synced_count INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (account_id, folder)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_emails_date_unix ON emails(date_unix)`,
	`CREATE INDEX IF NOT EXISTS idx_emails_trip_id ON emails(trip_id)`,
	`CREATE INDEX IF NOT EXISTS idx_emails_category ON emails(category)`,
	`CREATE INDEX IF NOT EXISTS idx_email_tags_tag ON email_tags(tag)`,
}

// Open initializes a SQLite store at path (file path or ":memory:") and runs idempotent migrations.
func Open(path string) (*Store, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, fmt.Errorf("database path is required")
	}

	inMemory := isMemoryDSN(trimmed)
	if !inMemory {
		dir := filepath.Dir(trimmed)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %s: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	}
	if !inMemory {
		pragmas = append(pragmas, "PRAGMA journal_mode = WAL")
	}

	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("configure sqlite (%s): %w", pragma, err)
		}
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return s, nil
}

func isMemoryDSN(path string) bool {
	lower := strings.ToLower(path)
	return lower == ":memory:" || strings.Contains(lower, "mode=memory") || strings.HasPrefix(lower, "file::memory:")
}

func (s *Store) migrate() error {
	for i, stmt := range migrations {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migration %d failed: %w", i+1, err)
		}
	}
	if err := s.repairEncodedTripTags(); err != nil {
		return fmt.Errorf("repair encoded trip tags: %w", err)
	}
	return nil
}

// repairEncodedTripTags fixes legacy email_tags rows stored with a percent-encoded
// colon (e.g. "trip%3Amy-trip") by decoding them to "trip:<id>" and backfilling
// emails.trip_id when the referenced trip exists and the email has no trip_id yet.
func (s *Store) repairEncodedTripTags() error {
	rows, err := s.db.Query(`SELECT message_id, tag FROM email_tags WHERE lower(tag) LIKE 'trip\%3a%' ESCAPE '\'`)
	if err != nil {
		return err
	}

	type encodedRow struct {
		messageID string
		rawTag    string
	}
	var toFix []encodedRow
	for rows.Next() {
		var r encodedRow
		if err := rows.Scan(&r.messageID, &r.rawTag); err != nil {
			_ = rows.Close()
			return err
		}
		toFix = append(toFix, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(toFix) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, r := range toFix {
		decoded, err := url.PathUnescape(r.rawTag)
		if err != nil || !strings.HasPrefix(decoded, "trip:") {
			continue
		}
		tripID := strings.TrimSpace(strings.TrimPrefix(decoded, "trip:"))
		if tripID == "" {
			continue
		}
		cleanTag := "trip:" + tripID

		if _, err := tx.Exec(`DELETE FROM email_tags WHERE message_id = ? AND tag = ?`, r.messageID, r.rawTag); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO email_tags (message_id, tag) VALUES (?, ?)`, r.messageID, cleanTag); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			UPDATE emails
			SET trip_id = ?
			WHERE message_id = ?
			  AND (trip_id IS NULL OR trip_id = '')
			  AND EXISTS (SELECT 1 FROM trips WHERE id = ?)
		`, tripID, r.messageID, tripID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// Ping verifies that the SQLite database connection is alive.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("store is not initialized")
	}
	return s.db.PingContext(ctx)
}

// Close closes the underlying SQLite database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
