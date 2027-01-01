package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/api/handlers"
	"github.com/zachatrocity/voyage/internal/classifier"
	"github.com/zachatrocity/voyage/internal/config"
	voyageimap "github.com/zachatrocity/voyage/internal/imap"
	"github.com/zachatrocity/voyage/internal/store"
	"github.com/zachatrocity/voyage/internal/testutil"
)

func TestEmailHandlers_SearchGetContentTagAndTravel(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if err := s.SeedDemoData(ctx); err != nil {
		t.Fatalf("SeedDemoData: %v", err)
	}

	h := handlers.NewEmailHandler(s)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/search", h.Search)
	e.GET("/api/v1/emails/travel", h.ListTravelEmails)
	e.GET("/api/v1/email/:id", h.GetEmail)
	e.GET("/api/v1/email/:id/content", h.GetEmailContent)
	e.POST("/api/v1/email/:id/tags/:tag", h.TagEmail)

	// 1. Wildcard search
	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/search?q=*", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var sr store.SearchResults
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if sr.Count == 0 || len(sr.Results) == 0 {
		t.Fatalf("expected seeded emails, got %+v", sr)
	}
	firstID := sr.Results[0].MessageID

	// 2. Travel emails endpoint
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/emails/travel", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// 3. Get single email
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/email/"+firstID, nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// 4. Get full content
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/email/"+firstID+"/content", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var content store.EmailContentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &content); err != nil {
		t.Fatalf("decode content: %v", err)
	}
	if content.Body == "" {
		t.Errorf("expected non-empty email body for %s", firstID)
	}

	// 5. Tag email
	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/email/"+firstID+"/tags/starred", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var tagged store.EmailResult
	if err := json.Unmarshal(rec.Body.Bytes(), &tagged); err != nil {
		t.Fatalf("decode tagged: %v", err)
	}
	found := false
	for _, tag := range tagged.Tags {
		if tag == "starred" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected tag 'starred' in %v", tagged.Tags)
	}
}

func TestClassifierUpdateReclassifiesStoredEmails(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: "custom@myair.example",
		Date:      time.Now().UTC(),
		From:      "MyAir <info@myair.example>",
		Subject:   "Boarding Pass Ready",
		Category:  "other",
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}

	classifier.SetConfigPath(filepath.Join(t.TempDir(), "classifiers.yaml"))
	h := handlers.NewClassifierHandler(s)
	e := testutil.NewTestEcho()
	e.PUT("/api/v1/classifiers", h.UpdateClassifiers)

	req, rec := testutil.NewRequest(http.MethodPut, "/api/v1/classifiers", map[string]any{
		"categories": map[string]any{
			"flight": map[string]any{
				"domains":          []string{"myair.example"},
				"subject_keywords": []string{"boarding pass"},
			},
		},
	})
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	got, err := s.GetEmail(ctx, "custom@myair.example")
	if err != nil || got == nil {
		t.Fatalf("GetEmail: %v", err)
	}
	if got.Category != "flight" {
		t.Errorf("expected reclassified category 'flight', got %q", got.Category)
	}
}

func TestSyncHandlers_StatusAndTriggerWithoutAccounts(t *testing.T) {
	s := openTestStore(t)
	syncer := voyageimap.NewSyncer([]config.IMAPAccount{}, nil, nil, time.Minute)
	h := handlers.NewSyncHandler(syncer, s)

	e := testutil.NewTestEcho()
	e.GET("/api/v1/sync/status", h.GetSyncStatus)
	e.POST("/api/v1/sync", h.TriggerSync)

	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/sync/status", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/sync", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

func TestEmailHandlers_PercentEncodedGmailMessageID(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	msgID := "CALiWgX5-abc+def123@mail.gmail.com"
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID:   msgID,
		AccountID:   "user@gmail.com",
		Date:        time.Now().UTC(),
		From:        "Delta <no-reply@delta.com>",
		Subject:     "Flight Confirmation",
		BodyText:    "Your flight is confirmed.",
		BodyPreview: "Your flight is confirmed.",
		Category:    "flight",
		Tags:        []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}
	if _, err := s.CreateTrip(ctx, "gmail-trip", "Gmail Trip"); err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}

	eh := handlers.NewEmailHandler(s)
	th := handlers.NewTripHandler(s)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/email/:id", eh.GetEmail)
	e.GET("/api/v1/email/:id/content", eh.GetEmailContent)
	e.POST("/api/v1/email/:id/tags/:tag", eh.TagEmail)
	e.POST("/api/v1/email/:id/trip/:tripId", th.AssociateTripEmail)

	encoded := url.PathEscape(msgID)

	// GET email with percent-encoded Message-ID (%2B, %40)
	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/email/"+encoded, nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var email store.EmailResult
	if err := json.Unmarshal(rec.Body.Bytes(), &email); err != nil {
		t.Fatalf("decode email: %v", err)
	}
	if email.MessageID != msgID {
		t.Errorf("expected MessageID %q, got %q", msgID, email.MessageID)
	}

	// GET email content
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/email/"+encoded+"/content", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// POST tag
	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/email/"+encoded+"/tags/travel", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	// POST associate with trip
	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/email/"+encoded+"/trip/gmail-trip", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

func TestEmailHandlers_PercentEncodedTripTagAssociatesEmailAndTimeline(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	trip1, err := s.CreateTrip(ctx, "Summer Cruise 2026", "Jul 10 - Jul 18")
	if err != nil {
		t.Fatalf("CreateTrip 1: %v", err)
	}
	trip2, err := s.CreateTrip(ctx, "Fall Getaway 2026", "Oct 2 - Oct 6")
	if err != nil {
		t.Fatalf("CreateTrip 2: %v", err)
	}

	msgID := "CALiWgX5+flight@mail.gmail.com"
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: msgID,
		Date:      time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC),
		From:      "Delta <no-reply@delta.com>",
		Subject:   "Flight Confirmation DL-442",
		Category:  "flight",
		Tags:      []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}

	eh := handlers.NewEmailHandler(s)
	th := handlers.NewTripHandler(s)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/email/:id/tags/:tag", eh.TagEmail)
	e.GET("/api/v1/trips/:id/emails", th.ListTripEmails)
	e.GET("/api/v1/trips", th.ListTrips)

	encodedID := url.PathEscape(msgID)
	// Simulate urlencoding::encode("trip:<id>") which encodes ":" as "%3A"
	encodedTag := "trip%3A" + trip1.ID

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/email/"+encodedID+"/tags/"+encodedTag, nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var tagged store.EmailResult
	if err := json.Unmarshal(rec.Body.Bytes(), &tagged); err != nil {
		t.Fatalf("decode tagged email: %v", err)
	}
	if tagged.TripID != trip1.ID {
		t.Fatalf("expected TripID %q, got %q (tags=%v)", trip1.ID, tagged.TripID, tagged.Tags)
	}

	// Timeline endpoint must now include the tagged email
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/trips/"+trip1.ID+"/emails", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var timeline struct {
		TripID string                   `json:"trip_id"`
		Emails []handlers.TripEmailItem `json:"emails"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &timeline); err != nil {
		t.Fatalf("decode trip emails: %v", err)
	}
	if len(timeline.Emails) != 1 || timeline.Emails[0].MessageID != msgID {
		t.Fatalf("expected 1 timeline email (%q), got %+v", msgID, timeline.Emails)
	}

	// Re-tagging to trip2 via percent-encoded tag should move the email from trip1 to trip2
	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/email/"+encodedID+"/tags/trip%3A"+trip2.ID, nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	trip1Emails, err := s.ListTripEmails(ctx, trip1.ID)
	if err != nil {
		t.Fatalf("ListTripEmails trip1: %v", err)
	}
	if len(trip1Emails) != 0 {
		t.Fatalf("expected trip1 to have 0 emails after re-tag, got %d", len(trip1Emails))
	}
	trip2Emails, err := s.ListTripEmails(ctx, trip2.ID)
	if err != nil {
		t.Fatalf("ListTripEmails trip2: %v", err)
	}
	if len(trip2Emails) != 1 || trip2Emails[0].MessageID != msgID {
		t.Fatalf("expected trip2 to have 1 email (%q), got %+v", msgID, trip2Emails)
	}
}
