package imap

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/zachatrocity/voyage/internal/config"
)

type fetchCall struct {
	accountID   string
	folder      string
	uidValidity uint32
	lastUID     uint32
}

type fakeMailSource struct {
	mu      sync.Mutex
	calls   []fetchCall
	handler func(ctx context.Context, acct config.IMAPAccount, folder string, uidValidity, lastUID uint32) (*FetchResult, error)
}

func (f *fakeMailSource) FetchNew(ctx context.Context, acct config.IMAPAccount, folder string, uidValidity, lastUID uint32) (*FetchResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fetchCall{
		accountID:   acct.ID,
		folder:      folder,
		uidValidity: uidValidity,
		lastUID:     lastUID,
	})
	h := f.handler
	f.mu.Unlock()

	return h(ctx, acct, folder, uidValidity, lastUID)
}

func (f *fakeMailSource) getCalls() []fetchCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fetchCall, len(f.calls))
	copy(out, f.calls)
	return out
}

type cursorState struct {
	uidValidity uint32
	lastUID     uint32
	syncedDelta int
	syncErr     string
}

type memorySyncStore struct {
	mu      sync.Mutex
	cursors map[string]cursorState
	emails  map[string]ParsedEmail
}

func newMemorySyncStore() *memorySyncStore {
	return &memorySyncStore{
		cursors: make(map[string]cursorState),
		emails:  make(map[string]ParsedEmail),
	}
}

func cursorKey(accountID, folder string) string {
	return accountID + "\x00" + folder
}

func (m *memorySyncStore) GetSyncCursor(_ context.Context, accountID, folder string) (uint32, uint32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.cursors[cursorKey(accountID, folder)]
	return st.uidValidity, st.lastUID, nil
}

func (m *memorySyncStore) SaveSyncCursor(_ context.Context, accountID, folder string, uidValidity, lastUID uint32, syncedDelta int, syncErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cursors[cursorKey(accountID, folder)] = cursorState{
		uidValidity: uidValidity,
		lastUID:     lastUID,
		syncedDelta: syncedDelta,
		syncErr:     syncErr,
	}
	return nil
}

func (m *memorySyncStore) UpsertSyncedEmail(_ context.Context, email ParsedEmail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.emails[email.MessageID] = email
	return nil
}

func TestSyncOnceInitialParsesClassifiesAndSavesCursor(t *testing.T) {
	rawMultipart := strings.Join([]string{
		"Message-ID: <flight-001@delta.com>",
		"Date: Tue, 15 Jul 2025 14:30:00 +0000",
		"From: Delta Air Lines <no-reply@delta.com>",
		"Subject: Your Flight Confirmation DL123",
		"MIME-Version: 1.0",
		`Content-Type: multipart/alternative; boundary="b1"`,
		"",
		"--b1",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Departing LAX to JFK on July 20.",
		"--b1",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<html><body><p>Departing <b>LAX</b> to <b>JFK</b></p><script>alert(1)</script></body></html>",
		"--b1--",
	}, "\r\n")

	acct := config.IMAPAccount{
		ID:      "gmail-main",
		Host:    "imap.gmail.com",
		Port:    993,
		Folders: []string{"INBOX"},
		TLS:     true,
	}

	source := &fakeMailSource{
		handler: func(_ context.Context, _ config.IMAPAccount, folder string, _, _ uint32) (*FetchResult, error) {
			return &FetchResult{
				Folder:      folder,
				UIDValidity: 777,
				LastUID:     42,
				Messages: []FetchedMessage{
					{
						AccountID:    acct.ID,
						Folder:       folder,
						UID:          42,
						InternalDate: time.Date(2025, 7, 15, 14, 31, 0, 0, time.UTC),
						Flags:        []string{`\Flagged`},
						Raw:          []byte(rawMultipart),
					},
				},
			}, nil
		},
	}

	store := newMemorySyncStore()
	syncer := NewSyncer([]config.IMAPAccount{acct}, source, store, time.Minute)

	if err := syncer.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce() unexpected error: %v", err)
	}

	stored, ok := store.emails["flight-001@delta.com"]
	if !ok {
		t.Fatalf("expected stored email flight-001@delta.com, got keys: %v", store.emails)
	}
	if stored.Category != "flight" {
		t.Errorf("Category = %q, want flight", stored.Category)
	}
	if stored.AccountID != "gmail-main" || stored.Folder != "INBOX" || stored.UID != 42 {
		t.Errorf("unexpected metadata: account=%q folder=%q uid=%d", stored.AccountID, stored.Folder, stored.UID)
	}
	if stored.ThreadID != "flight-001@delta.com" {
		t.Errorf("ThreadID = %q, want flight-001@delta.com", stored.ThreadID)
	}
	if !strings.Contains(stored.BodyText, "Departing LAX to JFK") {
		t.Errorf("BodyText = %q", stored.BodyText)
	}
	if strings.Contains(stored.BodyHTML, "<script>") || !strings.Contains(stored.BodyHTML, "<b>LAX</b>") {
		t.Errorf("BodyHTML not properly extracted/sanitized: %q", stored.BodyHTML)
	}
	wantTags := []string{"flagged", "inbox", "unread"}
	if !reflect.DeepEqual(stored.Tags, wantTags) {
		t.Errorf("Tags = %v, want %v", stored.Tags, wantTags)
	}

	uv, lastUID, err := store.GetSyncCursor(context.Background(), acct.ID, "INBOX")
	if err != nil {
		t.Fatalf("GetSyncCursor: %v", err)
	}
	if uv != 777 || lastUID != 42 {
		t.Errorf("cursor = (%d, %d), want (777, 42)", uv, lastUID)
	}

	st := syncer.Status()
	if !st.Enabled || st.Running || st.LastError != "" || st.LastCompletedAt == nil {
		t.Errorf("unexpected sync status: %+v", st)
	}
	if len(st.Accounts) != 1 || st.Accounts[0].MessagesSynced != 1 || st.Accounts[0].LastError != "" {
		t.Errorf("unexpected account status: %+v", st.Accounts)
	}
}

func TestSyncOnceIncrementalPassesStoredCursor(t *testing.T) {
	acct := config.IMAPAccount{
		ID:      "purely",
		Host:    "imap.purelymail.com",
		Port:    993,
		Folders: []string{"INBOX"},
		TLS:     true,
	}

	store := newMemorySyncStore()
	_ = store.SaveSyncCursor(context.Background(), acct.ID, "INBOX", 9001, 150, 0, "")

	source := &fakeMailSource{
		handler: func(_ context.Context, _ config.IMAPAccount, folder string, uidValidity, lastUID uint32) (*FetchResult, error) {
			return &FetchResult{
				Folder:      folder,
				UIDValidity: uidValidity,
				LastUID:     lastUID + 5,
				Messages: []FetchedMessage{
					{
						AccountID: acct.ID,
						Folder:    folder,
						UID:       155,
						Flags:     []string{`\Seen`},
						Raw: []byte("Message-ID: <hotel-155@marriott.com>\r\n" +
							"From: reservations@marriott.com\r\n" +
							"Subject: Hotel Check-In Reminder\r\n\r\n" +
							"See you at check-in."),
					},
				},
			}, nil
		},
	}

	syncer := NewSyncer([]config.IMAPAccount{acct}, source, store, time.Minute)
	if err := syncer.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}

	calls := source.getCalls()
	if len(calls) != 1 {
		t.Fatalf("len(calls) = %d, want 1", len(calls))
	}
	if calls[0].uidValidity != 9001 || calls[0].lastUID != 150 {
		t.Errorf("FetchNew called with cursor (%d, %d), want (9001, 150)", calls[0].uidValidity, calls[0].lastUID)
	}

	stored, ok := store.emails["hotel-155@marriott.com"]
	if !ok {
		t.Fatalf("expected hotel-155@marriott.com to be stored")
	}
	if stored.Category != "hotel" {
		t.Errorf("Category = %q, want hotel", stored.Category)
	}
	// \Seen flag set, so "unread" should not be present.
	wantTags := []string{"inbox"}
	if !reflect.DeepEqual(stored.Tags, wantTags) {
		t.Errorf("Tags = %v, want %v", stored.Tags, wantTags)
	}

	uv, lastUID, _ := store.GetSyncCursor(context.Background(), acct.ID, "INBOX")
	if uv != 9001 || lastUID != 155 {
		t.Errorf("updated cursor = (%d, %d), want (9001, 155)", uv, lastUID)
	}
}

func TestSyncOnceFallbackMessageIDWhenMissing(t *testing.T) {
	acct := config.IMAPAccount{
		ID:      "no-msgid",
		Host:    "imap.example.net",
		Port:    993,
		Folders: []string{"Travel"},
		TLS:     true,
	}

	internalDate := time.Date(2025, 8, 1, 10, 0, 0, 0, time.UTC)
	source := &fakeMailSource{
		handler: func(_ context.Context, _ config.IMAPAccount, folder string, _, _ uint32) (*FetchResult, error) {
			return &FetchResult{
				Folder:      folder,
				UIDValidity: 55,
				LastUID:     88,
				Messages: []FetchedMessage{
					{
						AccountID:    acct.ID,
						Folder:       folder,
						UID:          88,
						InternalDate: internalDate,
						Raw:          []byte("From: alerts@hertz.com\r\nSubject: Car Rental Pickup\r\n\r\nVehicle ready."),
					},
				},
			}, nil
		},
	}

	store := newMemorySyncStore()
	syncer := NewSyncer([]config.IMAPAccount{acct}, source, store, time.Minute)
	if err := syncer.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}

	wantID := "imap-uid-88@imap.example.net"
	stored, ok := store.emails[wantID]
	if !ok {
		t.Fatalf("expected fallback message ID %q, got %v", wantID, store.emails)
	}
	if stored.ThreadID != wantID {
		t.Errorf("ThreadID = %q, want %q", stored.ThreadID, wantID)
	}
	if !stored.Date.Equal(internalDate) {
		t.Errorf("Date = %v, want InternalDate fallback %v", stored.Date, internalDate)
	}
	if stored.Category != "car_rental" {
		t.Errorf("Category = %q, want car_rental", stored.Category)
	}
}

func TestSyncOnceFolderErrorDoesNotAbortOthers(t *testing.T) {
	acct1 := config.IMAPAccount{
		ID:      "acct-1",
		Host:    "imap.one.test",
		Folders: []string{"BrokenFolder", "GoodFolder"},
	}
	acct2 := config.IMAPAccount{
		ID:      "acct-2",
		Host:    "imap.two.test",
		Folders: []string{"INBOX"},
	}

	source := &fakeMailSource{
		handler: func(_ context.Context, acct config.IMAPAccount, folder string, _, _ uint32) (*FetchResult, error) {
			if folder == "BrokenFolder" {
				return nil, errors.New("mailbox select failed")
			}
			return &FetchResult{
				Folder:      folder,
				UIDValidity: 10,
				LastUID:     1,
				Messages: []FetchedMessage{
					{
						AccountID: acct.ID,
						Folder:    folder,
						UID:       1,
						Raw: []byte("Message-ID: <" + acct.ID + "-" + folder + "@test>\r\n" +
							"From: info@viator.com\r\nSubject: Tour Ticket\r\n\r\nEnjoy!"),
					},
				},
			}, nil
		},
	}

	store := newMemorySyncStore()
	syncer := NewSyncer([]config.IMAPAccount{acct1, acct2}, source, store, time.Minute)
	err := syncer.SyncOnce(context.Background())
	if err == nil {
		t.Fatalf("expected error from BrokenFolder, got nil")
	}

	if _, ok := store.emails["acct-1-GoodFolder@test"]; !ok {
		t.Errorf("expected acct-1 GoodFolder to still sync")
	}
	if _, ok := store.emails["acct-2-INBOX@test"]; !ok {
		t.Errorf("expected acct-2 INBOX to still sync")
	}

	st := syncer.Status()
	if !strings.Contains(st.LastError, "mailbox select failed") {
		t.Errorf("SyncStatus.LastError = %q, expected mailbox select failed", st.LastError)
	}
	if !strings.Contains(st.Accounts[0].LastError, "mailbox select failed") {
		t.Errorf("Accounts[0].LastError = %q", st.Accounts[0].LastError)
	}
	if st.Accounts[0].MessagesSynced != 1 {
		t.Errorf("Accounts[0].MessagesSynced = %d, want 1", st.Accounts[0].MessagesSynced)
	}
	if st.Accounts[1].LastError != "" || st.Accounts[1].MessagesSynced != 1 {
		t.Errorf("Accounts[1] = %+v, want clean sync with 1 message", st.Accounts[1])
	}
}

func TestTriggerSyncDeduplicatesConcurrentCalls(t *testing.T) {
	acct := config.IMAPAccount{
		ID:      "concurrent",
		Host:    "imap.example.com",
		Folders: []string{"INBOX"},
	}

	started := make(chan struct{})
	release := make(chan struct{})

	source := &fakeMailSource{
		handler: func(_ context.Context, _ config.IMAPAccount, folder string, _, _ uint32) (*FetchResult, error) {
			close(started)
			<-release
			return &FetchResult{Folder: folder, UIDValidity: 1, LastUID: 1}, nil
		},
	}

	store := newMemorySyncStore()
	syncer := NewSyncer([]config.IMAPAccount{acct}, source, store, time.Minute)

	const callers = 8
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		startedHits int
	)

	if !syncer.TriggerSync(context.Background()) {
		t.Fatalf("first TriggerSync() = false, want true")
	}
	<-started

	if !syncer.Status().Running {
		t.Errorf("expected Status().Running == true while sync in flight")
	}

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if syncer.TriggerSync(context.Background()) {
				mu.Lock()
				startedHits++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if startedHits != 0 {
		t.Errorf("concurrent TriggerSync returned true %d times while sync in flight, want 0", startedHits)
	}

	close(release)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !syncer.Status().Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if syncer.Status().Running {
		t.Fatalf("syncer stayed Running after release")
	}
	if len(source.getCalls()) != 1 {
		t.Errorf("FetchNew called %d times, want 1", len(source.getCalls()))
	}
}

func TestSelectUIDsToFetchAndSearchCriteriaHelpers(t *testing.T) {
	// IMAP UID SEARCH n:* may return the highest UID even if <= lastUID.
	got := selectUIDsToFetch([]goimap.UID{50, 10, 40, 20, 30, 5}, 15, 2)
	want := []goimap.UID{40, 50}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("selectUIDsToFetch = %v, want %v", got, want)
	}

	inc := buildSearchCriteria(100, 365, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if len(inc.UID) != 1 || inc.UID[0].String() != "101:*" {
		t.Errorf("incremental UID criteria = %v, want 101:*", inc.UID)
	}
	if !inc.Since.IsZero() {
		t.Errorf("incremental search should not set Since, got %v", inc.Since)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	initial := buildSearchCriteria(0, 30, now)
	if len(initial.UID) != 0 {
		t.Errorf("initial search should not set UID, got %v", initial.UID)
	}
	wantSince := now.AddDate(0, 0, -30)
	if !initial.Since.Equal(wantSince) {
		t.Errorf("initial Since = %v, want %v", initial.Since, wantSince)
	}
}

func TestSyncerStartInitialAndCancel(t *testing.T) {
	acct := config.IMAPAccount{
		ID:      "bg",
		Host:    "imap.example.com",
		Folders: []string{"INBOX"},
	}

	syncedCh := make(chan struct{}, 2)
	source := &fakeMailSource{
		handler: func(_ context.Context, _ config.IMAPAccount, folder string, _, _ uint32) (*FetchResult, error) {
			select {
			case syncedCh <- struct{}{}:
			default:
			}
			return &FetchResult{Folder: folder, UIDValidity: 1, LastUID: 1}, nil
		},
	}

	store := newMemorySyncStore()
	syncer := NewSyncer([]config.IMAPAccount{acct}, source, store, 50*time.Millisecond)
	syncer.initialDelay = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	syncer.Start(ctx)

	select {
	case <-syncedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background initial sync")
	}

	cancel()
}
