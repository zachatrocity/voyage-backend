package imap

import (
	"context"
	"time"

	"github.com/zachatrocity/voyage/internal/config"
)

// FetchedMessage represents a single raw RFC822 message fetched from an IMAP mailbox.
type FetchedMessage struct {
	AccountID    string
	Folder       string
	UID          uint32
	InternalDate time.Time
	Flags        []string
	Raw          []byte
}

// FetchResult holds the messages and updated cursor state returned by a mailbox fetch.
type FetchResult struct {
	Folder      string
	UIDValidity uint32
	LastUID     uint32
	Messages    []FetchedMessage
}

// ParsedEmail represents a normalized, classified email ready to be persisted.
type ParsedEmail struct {
	MessageID   string
	AccountID   string
	Folder      string
	UID         uint32
	ThreadID    string
	Date        time.Time
	From        string
	Subject     string
	BodyPreview string
	BodyText    string
	BodyHTML    string
	Category    string
	Tags        []string
}

// MailSource fetches new messages from an IMAP account folder starting after a sync cursor.
type MailSource interface {
	FetchNew(ctx context.Context, acct config.IMAPAccount, folder string, uidValidity uint32, lastUID uint32) (*FetchResult, error)
}

// SyncStore persists IMAP sync cursors and parsed emails.
type SyncStore interface {
	GetSyncCursor(ctx context.Context, accountID, folder string) (uidValidity uint32, lastUID uint32, err error)
	SaveSyncCursor(ctx context.Context, accountID, folder string, uidValidity, lastUID uint32, syncedDelta int, syncErr string) error
	UpsertSyncedEmail(ctx context.Context, email ParsedEmail) error
}
