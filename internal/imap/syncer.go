package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zachatrocity/voyage/internal/classifier"
	"github.com/zachatrocity/voyage/internal/config"
	"github.com/zachatrocity/voyage/internal/email"
)

const (
	defaultBodyPreviewLen = 300
	defaultInitialDelay   = 2 * time.Second
)

// ErrSyncInProgress is returned by SyncOnce if another sync cycle is already running.
var ErrSyncInProgress = errors.New("imap sync already in progress")

// AccountStatus summarizes sync state for one configured IMAP account.
type AccountStatus struct {
	AccountID      string     `json:"account_id"`
	Folders        []string   `json:"folders"`
	LastSyncAt     *time.Time `json:"last_sync_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	MessagesSynced int        `json:"messages_synced"`
}

// SyncStatus summarizes overall syncer state across all configured accounts.
type SyncStatus struct {
	Running         bool            `json:"running"`
	Enabled         bool            `json:"enabled"`
	LastStartedAt   *time.Time      `json:"last_started_at,omitempty"`
	LastCompletedAt *time.Time      `json:"last_completed_at,omitempty"`
	LastError       string          `json:"last_error,omitempty"`
	Accounts        []AccountStatus `json:"accounts"`
}

// Syncer coordinates periodic and on-demand IMAP ingestion across configured accounts.
type Syncer struct {
	accounts     []config.IMAPAccount
	source       MailSource
	store        SyncStore
	interval     time.Duration
	initialDelay time.Duration

	startOnce sync.Once

	mu              sync.Mutex
	running         bool
	lastStartedAt   *time.Time
	lastCompletedAt *time.Time
	lastError       string
	accountStatus   []AccountStatus
}

// NewSyncer constructs a Syncer for the provided accounts, mail source, and store.
func NewSyncer(accounts []config.IMAPAccount, source MailSource, store SyncStore, interval time.Duration) *Syncer {
	if interval <= 0 {
		interval = config.DefaultSyncInterval
	}

	acctsCopy := make([]config.IMAPAccount, len(accounts))
	statusCopy := make([]AccountStatus, len(accounts))
	for i, acct := range accounts {
		a := acct
		if len(acct.Folders) > 0 {
			a.Folders = append([]string(nil), acct.Folders...)
		}
		acctsCopy[i] = a
		statusCopy[i] = AccountStatus{
			AccountID: a.ID,
			Folders:   append([]string(nil), a.Folders...),
		}
	}

	return &Syncer{
		accounts:      acctsCopy,
		source:        source,
		store:         store,
		interval:      interval,
		initialDelay:  defaultInitialDelay,
		accountStatus: statusCopy,
	}
}

// Start launches the background sync loop until ctx is canceled.
// It triggers an initial sync shortly after startup and repeats on the configured interval.
func (s *Syncer) Start(ctx context.Context) {
	if len(s.accounts) == 0 || s.source == nil || s.store == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.startOnce.Do(func() {
		go func() {
			delay := s.initialDelay
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}

			s.TriggerSync(ctx)

			ticker := time.NewTicker(s.interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.TriggerSync(ctx)
				}
			}
		}()
	})
}

// TriggerSync starts an asynchronous sync cycle if no sync is currently running
// and at least one account is configured.
func (s *Syncer) TriggerSync(ctx context.Context) bool {
	if len(s.accounts) == 0 || s.source == nil || s.store == nil {
		return false
	}
	if !s.tryBegin() {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		_ = s.runLockedSync(ctx)
	}()
	return true
}

// SyncOnce synchronously runs a single sync pass across all configured accounts and folders.
func (s *Syncer) SyncOnce(ctx context.Context) error {
	if len(s.accounts) == 0 {
		return nil
	}
	if s.source == nil || s.store == nil {
		return errors.New("imap syncer requires non-nil source and store")
	}
	if !s.tryBegin() {
		return ErrSyncInProgress
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.runLockedSync(ctx)
}

// Status returns a thread-safe snapshot of the current syncer and per-account status.
func (s *Syncer) Status() SyncStatus {
	s.mu.Lock()
	defer s.mu.Unlock()

	accounts := make([]AccountStatus, len(s.accountStatus))
	for i, st := range s.accountStatus {
		cp := AccountStatus{
			AccountID:      st.AccountID,
			Folders:        append([]string(nil), st.Folders...),
			LastError:      st.LastError,
			MessagesSynced: st.MessagesSynced,
		}
		if st.LastSyncAt != nil {
			t := *st.LastSyncAt
			cp.LastSyncAt = &t
		}
		accounts[i] = cp
	}

	status := SyncStatus{
		Running:   s.running,
		Enabled:   len(s.accounts) > 0 && s.source != nil && s.store != nil,
		LastError: s.lastError,
		Accounts:  accounts,
	}
	if s.lastStartedAt != nil {
		t := *s.lastStartedAt
		status.LastStartedAt = &t
	}
	if s.lastCompletedAt != nil {
		t := *s.lastCompletedAt
		status.LastCompletedAt = &t
	}
	return status
}

func (s *Syncer) tryBegin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return false
	}
	now := time.Now().UTC()
	s.running = true
	s.lastStartedAt = &now
	return true
}

func (s *Syncer) runLockedSync(ctx context.Context) error {
	var allErrs []string

	defer func() {
		completed := time.Now().UTC()
		s.mu.Lock()
		s.running = false
		s.lastCompletedAt = &completed
		s.lastError = strings.Join(allErrs, "; ")
		s.mu.Unlock()
	}()

	for i, acct := range s.accounts {
		if err := ctx.Err(); err != nil {
			allErrs = append(allErrs, err.Error())
			break
		}

		syncedCount, acctErr := s.syncAccount(ctx, acct)
		acctNow := time.Now().UTC()

		s.mu.Lock()
		s.accountStatus[i].LastSyncAt = &acctNow
		s.accountStatus[i].MessagesSynced += syncedCount
		if acctErr != nil {
			s.accountStatus[i].LastError = acctErr.Error()
		} else {
			s.accountStatus[i].LastError = ""
		}
		s.mu.Unlock()

		if acctErr != nil {
			allErrs = append(allErrs, fmt.Sprintf("%s: %v", acct.ID, acctErr))
		}
	}

	if len(allErrs) > 0 {
		return errors.New(strings.Join(allErrs, "; "))
	}
	return nil
}

func (s *Syncer) syncAccount(ctx context.Context, acct config.IMAPAccount) (int, error) {
	totalSynced := 0
	var folderErrs []string

	for _, folder := range acct.Folders {
		if err := ctx.Err(); err != nil {
			folderErrs = append(folderErrs, fmt.Sprintf("%s: %v", folder, err))
			break
		}

		synced, err := s.syncFolder(ctx, acct, folder)
		totalSynced += synced
		if err != nil {
			folderErrs = append(folderErrs, fmt.Sprintf("%s: %v", folder, err))
		}
	}

	if len(folderErrs) > 0 {
		return totalSynced, errors.New(strings.Join(folderErrs, "; "))
	}
	return totalSynced, nil
}

func (s *Syncer) syncFolder(ctx context.Context, acct config.IMAPAccount, folder string) (int, error) {
	uidValidity, lastUID, err := s.store.GetSyncCursor(ctx, acct.ID, folder)
	if err != nil {
		return 0, fmt.Errorf("get sync cursor: %w", err)
	}

	res, err := s.source.FetchNew(ctx, acct, folder, uidValidity, lastUID)
	if err != nil {
		_ = s.store.SaveSyncCursor(ctx, acct.ID, folder, uidValidity, lastUID, 0, err.Error())
		return 0, err
	}
	if res == nil {
		return 0, nil
	}

	committedUID := lastUID
	if uidValidity != 0 && res.UIDValidity != uidValidity {
		committedUID = 0
	}

	synced := 0
	var upsertErrs []string
	hitUpsertErr := false

	for _, msg := range res.Messages {
		parsed := convertFetchedMessage(acct, folder, res.Folder, msg)
		if err := s.store.UpsertSyncedEmail(ctx, parsed); err != nil {
			upsertErrs = append(upsertErrs, fmt.Sprintf("uid %d: %v", msg.UID, err))
			hitUpsertErr = true
			continue
		}
		synced++
		if !hitUpsertErr && msg.UID > committedUID {
			committedUID = msg.UID
		}
	}

	if !hitUpsertErr && res.LastUID > committedUID {
		committedUID = res.LastUID
	}

	errMsg := strings.Join(upsertErrs, "; ")
	if saveErr := s.store.SaveSyncCursor(ctx, acct.ID, folder, res.UIDValidity, committedUID, synced, errMsg); saveErr != nil {
		if errMsg != "" {
			return synced, fmt.Errorf("%s; save sync cursor: %w", errMsg, saveErr)
		}
		return synced, fmt.Errorf("save sync cursor: %w", saveErr)
	}

	if errMsg != "" {
		return synced, errors.New(errMsg)
	}
	return synced, nil
}

func convertFetchedMessage(acct config.IMAPAccount, configuredFolder, actualFolder string, msg FetchedMessage) ParsedEmail {
	parsed := email.ParseRawMessage(msg.Raw, defaultBodyPreviewLen)

	folder := msg.Folder
	if folder == "" {
		folder = actualFolder
	}
	if folder == "" {
		folder = configuredFolder
	}

	msgID := parsed.MessageID
	if msgID == "" {
		host := strings.TrimSpace(acct.Host)
		if host == "" {
			host = "imap.local"
		}
		msgID = email.NormalizeMessageID(fmt.Sprintf("<imap-uid-%d@%s>", msg.UID, host))
	}

	threadID := parsed.ThreadID
	if threadID == "" {
		threadID = msgID
	}

	msgDate := parsed.Date
	if msgDate.IsZero() && !msg.InternalDate.IsZero() {
		msgDate = msg.InternalDate.UTC()
	}

	cat := classifier.DetectCategory(parsed.Subject, parsed.From)

	return ParsedEmail{
		MessageID:   msgID,
		AccountID:   acct.ID,
		Folder:      folder,
		UID:         msg.UID,
		ThreadID:    threadID,
		Date:        msgDate,
		From:        parsed.From,
		Subject:     parsed.Subject,
		BodyPreview: parsed.BodyPreview,
		BodyText:    parsed.BodyText,
		BodyHTML:    parsed.BodyHTML,
		Category:    string(cat),
		Tags:        deriveTags(folder, msg.Flags),
	}
}

func deriveTags(folder string, flags []string) []string {
	tagSet := make(map[string]struct{})
	if strings.EqualFold(strings.TrimSpace(folder), "INBOX") {
		tagSet["inbox"] = struct{}{}
	}

	seen := false
	for _, f := range flags {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case `\seen`:
			seen = true
		case `\flagged`:
			tagSet["flagged"] = struct{}{}
		case `\answered`:
			tagSet["replied"] = struct{}{}
		case `\draft`:
			tagSet["draft"] = struct{}{}
		}
	}
	if !seen {
		tagSet["unread"] = struct{}{}
	}

	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return tags
}
