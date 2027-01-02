package store

import "time"

// SortType represents the sort order for email search results.
type SortType int

const (
	// SortOldestFirst sorts emails chronologically from oldest to newest.
	SortOldestFirst SortType = iota
	// SortNewestFirst sorts emails reverse-chronologically from newest to oldest.
	SortNewestFirst
)

// EmailResult represents a single email metadata record returned by search and detail APIs.
type EmailResult struct {
	MessageID   string    `json:"message_id"`
	ThreadID    string    `json:"thread_id"`
	Date        time.Time `json:"date"`
	From        string    `json:"from"`
	Subject     string    `json:"subject"`
	Tags        []string  `json:"tags"`
	Filename    string    `json:"filename"`
	BodyPreview string    `json:"body_preview"`
	Category    string    `json:"category"`
	TripID      string    `json:"trip_id,omitempty"`
}

// EmailContentResponse represents full email body content for detail views.
type EmailContentResponse struct {
	MessageID string `json:"message_id"`
	Body      string `json:"body"`
	HTMLBody  string `json:"html_body,omitempty"`
}

// EmailFull represents an email metadata record along with its full plain-text
// and HTML bodies for on-read structured travel extraction.
type EmailFull struct {
	EmailResult
	BodyText string
	BodyHTML string
}

// SearchResults represents the results of an email search query.
type SearchResults struct {
	Query   string        `json:"query"`
	Count   int           `json:"count"`
	Results []EmailResult `json:"results"`
}

// EmailInput represents a parsed email to be inserted or updated in the store.
type EmailInput struct {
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

// TripRecord represents a trip along with its live associated email counts.
type TripRecord struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	DateRange      string    `json:"date_range"`
	EmailCount     int       `json:"email_count"`
	ConfirmedCount int       `json:"confirmed_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// SyncState tracks incremental IMAP synchronization state per account and folder.
type SyncState struct {
	AccountID   string     `json:"account_id"`
	Folder      string     `json:"folder"`
	UIDValidity uint32     `json:"uid_validity"`
	LastUID     uint32     `json:"last_uid"`
	LastSyncAt  *time.Time `json:"last_sync_at,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	SyncedCount int        `json:"synced_count"`
}
