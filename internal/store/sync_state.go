package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// GetSyncState retrieves the sync state for an account and folder.
// Returns a zero-value SyncState (populated with accountID and folder) and nil error if not present.
func (s *Store) GetSyncState(ctx context.Context, accountID, folder string) (*SyncState, error) {
	var (
		state      SyncState
		lastSyncAt sql.NullString
	)

	err := s.db.QueryRowContext(ctx, `
		SELECT account_id, folder, uid_validity, last_uid, last_sync_at, last_error, synced_count
		FROM sync_state
		WHERE account_id = ? AND folder = ?
	`, accountID, folder).Scan(
		&state.AccountID,
		&state.Folder,
		&state.UIDValidity,
		&state.LastUID,
		&lastSyncAt,
		&state.LastError,
		&state.SyncedCount,
	)
	if err == sql.ErrNoRows {
		return &SyncState{
			AccountID: accountID,
			Folder:    folder,
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get sync state (%s/%s): %w", accountID, folder, err)
	}

	if lastSyncAt.Valid && lastSyncAt.String != "" {
		if t := parseStoredDate(lastSyncAt.String, 0); !t.IsZero() {
			state.LastSyncAt = &t
		}
	}

	return &state, nil
}

// SaveSyncState inserts or updates the synchronization state for an account and folder.
func (s *Store) SaveSyncState(ctx context.Context, state SyncState) error {
	var lastSyncAt sql.NullString
	if state.LastSyncAt != nil && !state.LastSyncAt.IsZero() {
		lastSyncAt = sql.NullString{
			String: state.LastSyncAt.UTC().Format(time.RFC3339),
			Valid:  true,
		}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sync_state (account_id, folder, uid_validity, last_uid, last_sync_at, last_error, synced_count)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(account_id, folder) DO UPDATE SET
			uid_validity = excluded.uid_validity,
			last_uid     = excluded.last_uid,
			last_sync_at = excluded.last_sync_at,
			last_error   = excluded.last_error,
			synced_count = excluded.synced_count
	`,
		state.AccountID,
		state.Folder,
		state.UIDValidity,
		state.LastUID,
		lastSyncAt,
		state.LastError,
		state.SyncedCount,
	)
	if err != nil {
		return fmt.Errorf("save sync state (%s/%s): %w", state.AccountID, state.Folder, err)
	}
	return nil
}

// ListSyncStates returns all stored sync state records ordered by account and folder.
func (s *Store) ListSyncStates(ctx context.Context) ([]SyncState, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT account_id, folder, uid_validity, last_uid, last_sync_at, last_error, synced_count
		FROM sync_state
		ORDER BY account_id ASC, folder ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list sync states: %w", err)
	}
	defer func() { _ = rows.Close() }()

	states := []SyncState{}
	for rows.Next() {
		var (
			st         SyncState
			lastSyncAt sql.NullString
		)
		if err := rows.Scan(
			&st.AccountID,
			&st.Folder,
			&st.UIDValidity,
			&st.LastUID,
			&lastSyncAt,
			&st.LastError,
			&st.SyncedCount,
		); err != nil {
			return nil, fmt.Errorf("scan sync state: %w", err)
		}
		if lastSyncAt.Valid && lastSyncAt.String != "" {
			if t := parseStoredDate(lastSyncAt.String, 0); !t.IsZero() {
				st.LastSyncAt = &t
			}
		}
		states = append(states, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sync states: %w", err)
	}
	return states, nil
}
