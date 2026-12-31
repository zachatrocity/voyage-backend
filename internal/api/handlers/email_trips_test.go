package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/api/handlers"
	"github.com/zachatrocity/voyage/internal/store"
	"github.com/zachatrocity/voyage/internal/testutil"
)

func TestAssociateTripEmail_TripNotFound(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/email/:id/trip/:tripId", h.AssociateTripEmail)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/email/abc123@example.invalid/trip/nonexistent-trip", nil)
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusNotFound)
	testutil.AssertJSONKey(t, rec, "error", "trip not found")
}

func TestAssociateTripEmail_EmailNotFound(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.CreateTrip(context.Background(), "Test Trip", ""); err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}
	h := handlers.NewTripHandler(s)

	e := testutil.NewTestEcho()
	e.POST("/api/v1/email/:id/trip/:tripId", h.AssociateTripEmail)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/email/msg-123@example.invalid/trip/test-trip", nil)
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusNotFound)
	testutil.AssertJSONKey(t, rec, "error", "email not found")
}

func TestAssociateAndListTripEmails_EndToEnd(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if _, err := s.CreateTrip(ctx, "Disney Trip", "Jun 14 - Jun 18"); err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: "flight-1@delta.com",
		Date:      time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC),
		From:      "Delta <noreply@delta.com>",
		Subject:   "Flight Confirmation DL-442",
		Category:  "flight",
		Tags:      []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail: %v", err)
	}

	h := handlers.NewTripHandler(s)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/email/:id/trip/:tripId", h.AssociateTripEmail)
	e.GET("/api/v1/trips/:id/emails", h.ListTripEmails)
	e.GET("/api/v1/trips", h.ListTrips)

	// Associate email with trip
	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/email/flight-1@delta.com/trip/disney-trip", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.AssertJSONKey(t, rec, "trip_id", "disney-trip")

	// List trip emails
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/trips/disney-trip/emails", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var listBody struct {
		TripID string                   `json:"trip_id"`
		Emails []handlers.TripEmailItem `json:"emails"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode trip emails: %v", err)
	}
	if len(listBody.Emails) != 1 || listBody.Emails[0].MessageID != "flight-1@delta.com" {
		t.Fatalf("unexpected trip emails: %+v", listBody.Emails)
	}

	// ListTrips should now reflect live email_count = 1
	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/trips", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var tripsBody struct {
		Trips []struct {
			ID         string `json:"id"`
			EmailCount int    `json:"email_count"`
		} `json:"trips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tripsBody); err != nil {
		t.Fatalf("decode trips: %v", err)
	}
	if len(tripsBody.Trips) != 1 || tripsBody.Trips[0].EmailCount != 1 {
		t.Fatalf("expected live email_count=1, got %+v", tripsBody.Trips)
	}
}

func TestListTripEmails_TripNotFound(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/trips/:id/emails", h.ListTripEmails)

	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/trips/nonexistent/emails", nil)
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusNotFound)
	testutil.AssertJSONKey(t, rec, "error", "trip not found")
}
