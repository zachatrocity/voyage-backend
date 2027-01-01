package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/classifier"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close() failed: %v", err)
		}
	})
	return s
}

func TestOpenFileAndPing(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "nested", "voyage.db")

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dbPath, err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Re-open existing DB to confirm migrations are idempotent.
	s2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-Open(%q) failed: %v", dbPath, err)
	}
	defer func() { _ = s2.Close() }()
	if err := s2.Ping(ctx); err != nil {
		t.Fatalf("Ping after re-open failed: %v", err)
	}
}

func TestEmailUpsertGetContentAndNormalization(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	trip, err := s.CreateTrip(ctx, "Summer Cruise 2026", "2026-07-10 to 2026-07-18")
	if err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}

	date1 := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	err = s.UpsertEmail(ctx, EmailInput{
		MessageID:   "<abc-123@delta.com>",
		AccountID:   "acct-1",
		Folder:      "INBOX",
		UID:         42,
		ThreadID:    "<thread-1@delta.com>",
		Date:        date1,
		From:        "Delta Air Lines <noreply@delta.com>",
		Subject:     "Flight DL-442 Confirmation",
		BodyPreview: "Preview v1",
		BodyText:    "Full text v1 with original-token",
		BodyHTML:    "<p>HTML v1</p>",
		Category:    "flight",
		Tags:        []string{"inbox", "travel"},
	})
	if err != nil {
		t.Fatalf("UpsertEmail insert: %v", err)
	}

	// Lookup with and without angle brackets.
	got, err := s.GetEmail(ctx, "<abc-123@delta.com>")
	if err != nil || got == nil {
		t.Fatalf("GetEmail with brackets: got=%v err=%v", got, err)
	}
	if got.MessageID != "abc-123@delta.com" {
		t.Fatalf("expected normalized MessageID, got %q", got.MessageID)
	}
	if got.ThreadID != "thread-1@delta.com" {
		t.Fatalf("expected normalized ThreadID, got %q", got.ThreadID)
	}
	if !got.Date.Equal(date1) {
		t.Fatalf("expected Date=%v, got %v", date1, got.Date)
	}

	gotNoBrackets, err := s.GetEmail(ctx, "abc-123@delta.com")
	if err != nil || gotNoBrackets == nil {
		t.Fatalf("GetEmail without brackets: got=%v err=%v", gotNoBrackets, err)
	}

	// Missing email returns (nil, nil).
	missing, err := s.GetEmail(ctx, "does-not-exist@example.com")
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing email, got (%v, %v)", missing, err)
	}
	missingContent, err := s.GetEmailContent(ctx, "does-not-exist@example.com")
	if err != nil || missingContent != nil {
		t.Fatalf("expected (nil, nil) for missing content, got (%v, %v)", missingContent, err)
	}

	// Add user tag and associate with trip.
	if _, err := s.TagEmail(ctx, "abc-123@delta.com", "important"); err != nil {
		t.Fatalf("TagEmail: %v", err)
	}
	if _, err := s.AssociateEmailTrip(ctx, "abc-123@delta.com", trip.ID); err != nil {
		t.Fatalf("AssociateEmailTrip: %v", err)
	}

	// Upsert again with updated metadata/body and a new tag:
	// must preserve existing trip_id and existing user tags!
	err = s.UpsertEmail(ctx, EmailInput{
		MessageID:   "abc-123@delta.com",
		AccountID:   "acct-1",
		Folder:      "INBOX",
		UID:         42,
		ThreadID:    "thread-1@delta.com",
		Date:        date1.Add(time.Hour),
		From:        "Delta Air Lines <noreply@delta.com>",
		Subject:     "Flight DL-442 Updated Boarding",
		BodyPreview: "Preview v2",
		BodyText:    "Full text v2 with refreshed-token",
		BodyHTML:    "<p>HTML v2</p>",
		Category:    "flight",
		Tags:        []string{"synced"},
	})
	if err != nil {
		t.Fatalf("UpsertEmail update: %v", err)
	}

	updated, err := s.GetEmail(ctx, "abc-123@delta.com")
	if err != nil || updated == nil {
		t.Fatalf("GetEmail after upsert: got=%v err=%v", updated, err)
	}
	if updated.Subject != "Flight DL-442 Updated Boarding" {
		t.Fatalf("expected updated subject, got %q", updated.Subject)
	}
	if updated.TripID != trip.ID {
		t.Fatalf("expected trip_id %q to be preserved, got %q", trip.ID, updated.TripID)
	}
	for _, wantTag := range []string{"inbox", "travel", "important", "synced", "trip:" + trip.ID} {
		if !slices.Contains(updated.Tags, wantTag) {
			t.Errorf("expected tag %q in %v", wantTag, updated.Tags)
		}
	}

	// Verify content endpoint and JSON contract.
	content, err := s.GetEmailContent(ctx, "<abc-123@delta.com>")
	if err != nil || content == nil {
		t.Fatalf("GetEmailContent: content=%v err=%v", content, err)
	}
	if content.Body != "Full text v2 with refreshed-token" || content.HTMLBody != "<p>HTML v2</p>" {
		t.Fatalf("unexpected content: %+v", content)
	}

	rawJSON, err := json.Marshal(updated)
	if err != nil {
		t.Fatalf("json.Marshal(EmailResult): %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, key := range []string{"message_id", "thread_id", "date", "from", "subject", "tags", "filename", "body_preview", "category", "trip_id"} {
		if _, ok := payload[key]; !ok {
			t.Errorf("expected JSON key %q in EmailResult payload: %s", key, string(rawJSON))
		}
	}

	// Verify FTS5 update trigger synced the updated body text.
	resNew, err := s.SearchEmails(ctx, "refreshed-token", 10, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails refreshed-token: %v", err)
	}
	if resNew.Count != 1 {
		t.Fatalf("expected 1 match for refreshed-token, got %d", resNew.Count)
	}
	resOld, err := s.SearchEmails(ctx, "original-token", 10, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails original-token: %v", err)
	}
	if resOld.Count != 0 {
		t.Fatalf("expected 0 matches for replaced original-token, got %d", resOld.Count)
	}
}

func TestTaggingAndTripAssociation(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	tripA, err := s.CreateTrip(ctx, "Trip Alpha", "2026-06-01")
	if err != nil {
		t.Fatalf("CreateTrip Alpha: %v", err)
	}
	tripB, err := s.CreateTrip(ctx, "Trip Beta", "2026-08-01")
	if err != nil {
		t.Fatalf("CreateTrip Beta: %v", err)
	}

	if err := s.UpsertEmail(ctx, EmailInput{
		MessageID: "msg-tag@example.com",
		Date:      time.Now().UTC(),
		From:      "noreply@hotel.com",
		Subject:   "Hotel Stay",
		Category:  "hotel",
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}

	// Missing email returns (nil, nil).
	if res, err := s.TagEmail(ctx, "missing@example.com", "inbox"); err != nil || res != nil {
		t.Fatalf("TagEmail missing: got (%v, %v)", res, err)
	}
	if res, err := s.RemoveTag(ctx, "missing@example.com", "inbox"); err != nil || res != nil {
		t.Fatalf("RemoveTag missing: got (%v, %v)", res, err)
	}
	if res, err := s.AssociateEmailTrip(ctx, "missing@example.com", tripA.ID); err != nil || res != nil {
		t.Fatalf("AssociateEmailTrip missing: got (%v, %v)", res, err)
	}

	// Associating with a nonexistent trip returns "not found" error.
	if _, err := s.AssociateEmailTrip(ctx, "msg-tag@example.com", "no-such-trip"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected 'not found' error for unknown trip, got %v", err)
	}

	// Tagging with trip:trip-alpha updates emails.trip_id and tags.
	res, err := s.TagEmail(ctx, "msg-tag@example.com", "trip:"+tripA.ID)
	if err != nil || res == nil {
		t.Fatalf("TagEmail tripA: res=%v err=%v", res, err)
	}
	if res.TripID != tripA.ID || !slices.Contains(res.Tags, "trip:"+tripA.ID) {
		t.Fatalf("expected tripA association, got %+v", res)
	}

	// Tagging with trip:nonexistent must NOT violate foreign key constraint and must replace prior trip:* tag.
	res, err = s.TagEmail(ctx, "msg-tag@example.com", "trip:manual-phantom")
	if err != nil || res == nil {
		t.Fatalf("TagEmail manual phantom trip: res=%v err=%v", res, err)
	}
	if slices.Contains(res.Tags, "trip:"+tripA.ID) {
		t.Fatalf("expected prior trip tag to be replaced, got tags %v", res.Tags)
	}
	if !slices.Contains(res.Tags, "trip:manual-phantom") {
		t.Fatalf("expected manual trip tag in %v", res.Tags)
	}

	// AssociateEmailTrip replaces manual trip:* tag with tripB and updates emails.trip_id.
	res, err = s.AssociateEmailTrip(ctx, "msg-tag@example.com", tripB.ID)
	if err != nil || res == nil {
		t.Fatalf("AssociateEmailTrip tripB: res=%v err=%v", res, err)
	}
	if res.TripID != tripB.ID {
		t.Fatalf("expected TripID=%q, got %q", tripB.ID, res.TripID)
	}
	if slices.Contains(res.Tags, "trip:manual-phantom") || !slices.Contains(res.Tags, "trip:"+tripB.ID) {
		t.Fatalf("unexpected tags after AssociateEmailTrip: %v", res.Tags)
	}

	// RemoveTag for matching trip:* clears emails.trip_id.
	res, err = s.RemoveTag(ctx, "msg-tag@example.com", "trip:"+tripB.ID)
	if err != nil || res == nil {
		t.Fatalf("RemoveTag tripB: res=%v err=%v", res, err)
	}
	if res.TripID != "" {
		t.Fatalf("expected cleared TripID after RemoveTag, got %q", res.TripID)
	}
	if slices.Contains(res.Tags, "trip:"+tripB.ID) {
		t.Fatalf("expected trip tag removed, got %v", res.Tags)
	}
}

func TestSearchEmailsFTS5FiltersAndFallback(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if err := s.SeedDemoData(ctx); err != nil {
		t.Fatalf("SeedDemoData: %v", err)
	}

	// Add one non-travel email to test ListTravelEmails vs SearchEmails("*").
	if err := s.UpsertEmail(ctx, EmailInput{
		MessageID:   "newsletter@shop.example",
		Date:        time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC),
		From:        "Weekly Deals <deals@shop.example>",
		Subject:     "Autumn Sale 50% Off",
		BodyPreview: "Big discounts on jackets",
		BodyText:    "Save big on autumn jackets and sweaters.",
		Category:    "other",
		Tags:        []string{"inbox", "promo"},
	}); err != nil {
		t.Fatalf("UpsertEmail non-travel: %v", err)
	}

	// "*" and "" return all 8 emails with accurate Count even when limited.
	allStar, err := s.SearchEmails(ctx, "*", 3, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails(*): %v", err)
	}
	if allStar.Count != 8 || len(allStar.Results) != 3 {
		t.Fatalf("expected Count=8 len=3, got Count=%d len=%d", allStar.Count, len(allStar.Results))
	}
	if allStar.Results[0].MessageID != "newsletter@shop.example" {
		t.Fatalf("expected newest email first, got %q", allStar.Results[0].MessageID)
	}

	allEmptyOldest, err := s.SearchEmails(ctx, "", 2, SortOldestFirst)
	if err != nil {
		t.Fatalf("SearchEmails(''): %v", err)
	}
	if allEmptyOldest.Count != 8 || len(allEmptyOldest.Results) != 2 {
		t.Fatalf("expected Count=8 len=2, got Count=%d len=%d", allEmptyOldest.Count, len(allEmptyOldest.Results))
	}
	if allEmptyOldest.Results[0].MessageID != "demo-flight-outbound-2026@delta.com" {
		t.Fatalf("expected oldest email first, got %q", allEmptyOldest.Results[0].MessageID)
	}

	// ListTravelEmails excludes category="other".
	travel, err := s.ListTravelEmails(ctx, 5)
	if err != nil {
		t.Fatalf("ListTravelEmails: %v", err)
	}
	if travel.Count != 7 || len(travel.Results) != 5 {
		t.Fatalf("expected travel Count=7 len=5, got Count=%d len=%d", travel.Count, len(travel.Results))
	}
	for _, r := range travel.Results {
		if r.Category == "other" || r.Category == "" {
			t.Errorf("unexpected non-travel email in ListTravelEmails: %+v", r)
		}
	}

	// Voyage frontend pill query with OR + hyphenated "e-ticket".
	flightPill, err := s.SearchEmails(ctx, "flight OR eticket OR e-ticket OR boarding OR confirmation", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails flight pill: %v", err)
	}
	if flightPill.Count < 2 {
		t.Fatalf("expected at least 2 matches for flight pill query, got %d", flightPill.Count)
	}

	// Hyphenated terms (e-ticket, check-in, DL-442) must not be treated as FTS5 NOT.
	for _, term := range []string{"e-ticket", "check-in", "DL-442"} {
		res, err := s.SearchEmails(ctx, term, 50, SortNewestFirst)
		if err != nil {
			t.Fatalf("SearchEmails(%q): %v", term, err)
		}
		if res.Count == 0 {
			t.Errorf("expected matches for hyphenated term %q, got 0", term)
		}
	}

	// Structured filters: tag:, trip:, from:, subject:, category:
	cruiseTagRes, err := s.SearchEmails(ctx, "tag:trip:caribbean-cruise-2026", 50, SortOldestFirst)
	if err != nil {
		t.Fatalf("SearchEmails tag:trip: %v", err)
	}
	if cruiseTagRes.Count != 4 {
		t.Fatalf("expected 4 emails for tag:trip:caribbean-cruise-2026, got %d", cruiseTagRes.Count)
	}

	tripFilterRes, err := s.SearchEmails(ctx, "trip:orlando-family-getaway-2026", 50, SortOldestFirst)
	if err != nil {
		t.Fatalf("SearchEmails trip:: %v", err)
	}
	if tripFilterRes.Count != 3 {
		t.Fatalf("expected 3 emails for trip:orlando-family-getaway-2026, got %d", tripFilterRes.Count)
	}

	fromRes, err := s.SearchEmails(ctx, "from:delta.com", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails from:delta.com: %v", err)
	}
	if fromRes.Count != 2 {
		t.Fatalf("expected 2 emails from delta.com, got %d", fromRes.Count)
	}

	subjRes, err := s.SearchEmails(ctx, `subject:"Icon of the Seas"`, 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails subject: %v", err)
	}
	if subjRes.Count != 1 {
		t.Fatalf("expected 1 match for subject Icon of the Seas, got %d", subjRes.Count)
	}

	catRes, err := s.SearchEmails(ctx, "category:car_rental", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails category:car_rental: %v", err)
	}
	if catRes.Count != 1 || catRes.Results[0].MessageID != "demo-car-hertz-2026@hertz.com" {
		t.Fatalf("unexpected category:car_rental results: %+v", catRes)
	}

	// Compound query mixing boolean operators, parentheses, fielded filters, and FTS terms.
	compoundRes, err := s.SearchEmails(ctx, "(from:marriott.com OR from:hilton.com) AND category:hotel", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails compound: %v", err)
	}
	if compoundRes.Count != 2 {
		t.Fatalf("expected 2 hotel matches, got %d", compoundRes.Count)
	}

	// Non-matching query must return non-nil empty slice.
	noMatch, err := s.SearchEmails(ctx, "xyzzy-nonexistent-term", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails noMatch: %v", err)
	}
	if noMatch.Count != 0 || noMatch.Results == nil || len(noMatch.Results) != 0 {
		t.Fatalf("expected Count=0 and non-nil empty Results, got %+v", noMatch)
	}

	// Unusual punctuation must not error (graceful parsing + LIKE fallback).
	for _, weird := range []string{"---", `"""`, "(((", "OR", "AND", "foo:bar:baz", "50% Off"} {
		res, err := s.SearchEmails(ctx, weird, 50, SortNewestFirst)
		if err != nil {
			t.Errorf("SearchEmails(%q) returned unexpected error: %v", weird, err)
			continue
		}
		if res.Results == nil {
			t.Errorf("SearchEmails(%q) returned nil Results slice", weird)
		}
	}
}

func TestTripsCRUDCountsAndDeleteCleanup(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	// Invalid trip name (empty slug).
	if _, err := s.CreateTrip(ctx, "!!!", ""); err == nil || !strings.Contains(err.Error(), "invalid trip name") {
		t.Fatalf("expected invalid trip name error, got %v", err)
	}

	trip, err := s.CreateTrip(ctx, "Europe Adventure 2026", "2026-09-01 to 2026-09-14")
	if err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}
	if trip.ID != "europe-adventure-2026" {
		t.Fatalf("expected slug europe-adventure-2026, got %q", trip.ID)
	}

	// Duplicate trip returns "already exists".
	if _, err := s.CreateTrip(ctx, "Europe Adventure 2026!", "2026-09-01"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already exists error, got %v", err)
	}

	// Missing trip returns "not found".
	if _, err := s.GetTrip(ctx, "missing-trip"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}

	// Insert two emails at different dates and associate them with the trip.
	t1 := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 9, 3, 14, 0, 0, 0, time.UTC)
	for _, in := range []EmailInput{
		{MessageID: "eu-2@example.com", Date: t2, From: "hotel@marriott.com", Subject: "Paris Hotel", Category: "hotel"},
		{MessageID: "eu-1@example.com", Date: t1, From: "noreply@united.com", Subject: "Flight to Paris", Category: "flight"},
	} {
		if err := s.UpsertEmail(ctx, in); err != nil {
			t.Fatalf("UpsertEmail: %v", err)
		}
		if _, err := s.AssociateEmailTrip(ctx, in.MessageID, trip.ID); err != nil {
			t.Fatalf("AssociateEmailTrip: %v", err)
		}
	}

	// ListTrips & GetTrip compute live email_count and confirmed_count.
	list, err := s.ListTrips(ctx)
	if err != nil {
		t.Fatalf("ListTrips: %v", err)
	}
	if len(list) != 1 || list[0].EmailCount != 2 || list[0].ConfirmedCount != 2 {
		t.Fatalf("expected 1 trip with EmailCount=2 ConfirmedCount=2, got %+v", list)
	}

	gotTrip, err := s.GetTrip(ctx, trip.ID)
	if err != nil {
		t.Fatalf("GetTrip: %v", err)
	}
	if gotTrip.EmailCount != 2 || gotTrip.ConfirmedCount != 2 {
		t.Fatalf("expected GetTrip counts=2, got %+v", gotTrip)
	}

	// ListTripEmails returns emails sorted oldest first.
	tripEmails, err := s.ListTripEmails(ctx, trip.ID)
	if err != nil {
		t.Fatalf("ListTripEmails: %v", err)
	}
	if len(tripEmails) != 2 || tripEmails[0].MessageID != "eu-1@example.com" || tripEmails[1].MessageID != "eu-2@example.com" {
		t.Fatalf("expected oldest-first trip emails [eu-1, eu-2], got %+v", tripEmails)
	}

	// DeleteTrip cleans up email_tags and clears emails.trip_id while preserving emails.
	if err := s.DeleteTrip(ctx, trip.ID); err != nil {
		t.Fatalf("DeleteTrip: %v", err)
	}
	if err := s.DeleteTrip(ctx, trip.ID); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found on second DeleteTrip, got %v", err)
	}

	emailAfter, err := s.GetEmail(ctx, "eu-1@example.com")
	if err != nil || emailAfter == nil {
		t.Fatalf("expected email to remain after trip delete, got (%v, %v)", emailAfter, err)
	}
	if emailAfter.TripID != "" {
		t.Fatalf("expected TripID cleared after DeleteTrip, got %q", emailAfter.TripID)
	}
	if slices.Contains(emailAfter.Tags, "trip:"+trip.ID) {
		t.Fatalf("expected trip tag removed after DeleteTrip, got %v", emailAfter.Tags)
	}
}

func TestReclassifyAll(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	inputs := []EmailInput{
		{MessageID: "r1@delta.com", From: "noreply@delta.com", Subject: "Boarding Pass", Category: "other"},
		{MessageID: "r2@marriott.com", From: "reservations@marriott.com", Subject: "Check-In Info", Category: "other"},
		{MessageID: "r3@friend.com", From: "alice@friend.com", Subject: "Weekend dinner", Category: "other"},
	}
	for _, in := range inputs {
		if err := s.UpsertEmail(ctx, in); err != nil {
			t.Fatalf("UpsertEmail: %v", err)
		}
	}

	changed, err := s.ReclassifyAll(ctx, func(subject, from string) string {
		return string(classifier.DetectCategory(subject, from))
	})
	if err != nil {
		t.Fatalf("ReclassifyAll: %v", err)
	}
	if changed != 2 {
		t.Fatalf("expected 2 reclassified emails, got %d", changed)
	}

	e1, _ := s.GetEmail(ctx, "r1@delta.com")
	e2, _ := s.GetEmail(ctx, "r2@marriott.com")
	e3, _ := s.GetEmail(ctx, "r3@friend.com")
	if e1.Category != "flight" || e2.Category != "hotel" || e3.Category != "other" {
		t.Fatalf("unexpected categories after ReclassifyAll: %q, %q, %q", e1.Category, e2.Category, e3.Category)
	}
}

func TestSyncState(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	// Missing state returns zero-value state with nil error.
	initial, err := s.GetSyncState(ctx, "gmail-main", "INBOX")
	if err != nil {
		t.Fatalf("GetSyncState missing: %v", err)
	}
	if initial.AccountID != "gmail-main" || initial.Folder != "INBOX" || initial.LastUID != 0 || initial.LastSyncAt != nil {
		t.Fatalf("unexpected initial SyncState: %+v", initial)
	}

	now := time.Date(2026, 6, 15, 12, 30, 0, 0, time.UTC)
	if err := s.SaveSyncState(ctx, SyncState{
		AccountID:   "gmail-main",
		Folder:      "INBOX",
		UIDValidity: 123456,
		LastUID:     999,
		LastSyncAt:  &now,
		LastError:   "",
		SyncedCount: 42,
	}); err != nil {
		t.Fatalf("SaveSyncState insert: %v", err)
	}

	// Upsert updates existing state.
	later := now.Add(5 * time.Minute)
	if err := s.SaveSyncState(ctx, SyncState{
		AccountID:   "gmail-main",
		Folder:      "INBOX",
		UIDValidity: 123456,
		LastUID:     1050,
		LastSyncAt:  &later,
		LastError:   "temporary timeout",
		SyncedCount: 55,
	}); err != nil {
		t.Fatalf("SaveSyncState upsert: %v", err)
	}

	if err := s.SaveSyncState(ctx, SyncState{
		AccountID:   "gmail-main",
		Folder:      "[Gmail]/All Mail",
		UIDValidity: 789,
		LastUID:     10,
		SyncedCount: 3,
	}); err != nil {
		t.Fatalf("SaveSyncState second folder: %v", err)
	}

	got, err := s.GetSyncState(ctx, "gmail-main", "INBOX")
	if err != nil {
		t.Fatalf("GetSyncState: %v", err)
	}
	if got.LastUID != 1050 || got.SyncedCount != 55 || got.LastError != "temporary timeout" || got.LastSyncAt == nil || !got.LastSyncAt.Equal(later) {
		t.Fatalf("unexpected SyncState after upsert: %+v", got)
	}

	list, err := s.ListSyncStates(ctx)
	if err != nil {
		t.Fatalf("ListSyncStates: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 sync states, got %d", len(list))
	}
}

func TestSeedDemoDataIdempotent(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if err := s.SeedDemoData(ctx); err != nil {
		t.Fatalf("first SeedDemoData: %v", err)
	}

	count, err := s.CountEmails(ctx)
	if err != nil {
		t.Fatalf("CountEmails: %v", err)
	}
	if count != 7 {
		t.Fatalf("expected 7 seeded emails, got %d", count)
	}

	trips, err := s.ListTrips(ctx)
	if err != nil {
		t.Fatalf("ListTrips: %v", err)
	}
	if len(trips) != 2 {
		t.Fatalf("expected 2 seeded trips, got %d", len(trips))
	}
	totalTripEmails := 0
	for _, tr := range trips {
		totalTripEmails += tr.EmailCount
		if tr.EmailCount != tr.ConfirmedCount {
			t.Errorf("trip %q: EmailCount=%d != ConfirmedCount=%d", tr.ID, tr.EmailCount, tr.ConfirmedCount)
		}
	}
	if totalTripEmails != 7 {
		t.Fatalf("expected 7 total trip-associated emails across 2 trips, got %d", totalTripEmails)
	}

	// Verify all 5 travel categories are represented.
	all, err := s.SearchEmails(ctx, "*", 50, SortNewestFirst)
	if err != nil {
		t.Fatalf("SearchEmails(*): %v", err)
	}
	cats := map[string]int{}
	for _, e := range all.Results {
		cats[e.Category]++
	}
	for _, want := range []string{"flight", "hotel", "cruise", "car_rental", "activity"} {
		if cats[want] == 0 {
			t.Errorf("expected seeded demo data to contain category %q, got counts %v", want, cats)
		}
	}

	// Second call must be a no-op.
	if err := s.SeedDemoData(ctx); err != nil {
		t.Fatalf("second SeedDemoData: %v", err)
	}
	count2, err := s.CountEmails(ctx)
	if err != nil || count2 != 7 {
		t.Fatalf("expected CountEmails=7 after idempotent seed, got (%d, %v)", count2, err)
	}
}

func TestRepairEncodedTripTagsOnReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "voyage.db")

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	trip, err := s.CreateTrip(ctx, "Japan 2026", "Nov 1 - Nov 12")
	if err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}
	if err := s.UpsertEmail(ctx, EmailInput{
		MessageID: "ana-1@ana.co.jp",
		Date:      time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC),
		From:      "ANA <noreply@ana.co.jp>",
		Subject:   "ANA Flight Confirmation NH-105",
		Category:  "flight",
		Tags:      []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}

	// Simulate legacy broken tag stored before URL-unescaping fix.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO email_tags (message_id, tag) VALUES (?, ?)`, "ana-1@ana.co.jp", "trip%3A"+trip.ID); err != nil {
		t.Fatalf("insert broken tag: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen store; migration should repair the encoded tag and backfill emails.trip_id.
	s2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer func() { _ = s2.Close() }()

	got, err := s2.GetEmail(ctx, "ana-1@ana.co.jp")
	if err != nil || got == nil {
		t.Fatalf("GetEmail after repair: got=%v err=%v", got, err)
	}
	if got.TripID != trip.ID {
		t.Fatalf("expected repaired TripID %q, got %q (tags=%v)", trip.ID, got.TripID, got.Tags)
	}
	if !slices.Contains(got.Tags, "trip:"+trip.ID) {
		t.Fatalf("expected repaired tag %q in %v", "trip:"+trip.ID, got.Tags)
	}
	if slices.Contains(got.Tags, "trip%3A"+trip.ID) {
		t.Fatalf("expected encoded tag to be removed, still in %v", got.Tags)
	}

	tripEmails, err := s2.ListTripEmails(ctx, trip.ID)
	if err != nil {
		t.Fatalf("ListTripEmails: %v", err)
	}
	if len(tripEmails) != 1 || tripEmails[0].MessageID != "ana-1@ana.co.jp" {
		t.Fatalf("expected 1 repaired trip email, got %+v", tripEmails)
	}
}
