package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/api/handlers"
	"github.com/zachatrocity/voyage/internal/extractor"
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

func TestListTripEmails_ChronologicalEventSortAndSummary(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if _, err := s.CreateTrip(ctx, "SoCal Family Trip", "Mar 17 - Mar 23, 2027"); err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}

	// Email 1: Disneyland Hotel sent EARLIER (Dec 28) than flight (Dec 30),
	// but its event_date (2027-03-20) is LATER than the flight (2027-03-17)!
	// Also stored with stale category "flight" to prove on-read refinement to "hotel".
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID:   "disney-hotel@disneyonline.com",
		Date:        time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC),
		From:        `"Disneyland Reservations" <dlr.guest.mail@disneyonline.com>`,
		Subject:     "Disneyland Confirmation (#20090708)",
		BodyPreview: "Hotel Confirmation Number: 20090708 at Disneyland Hotel.",
		BodyText:    "Hotel Confirmation Number: 20090708 Order Date: December 28, 2026 Disneyland Hotel Check-In: Sat, Mar 20, 2027 Check Out: Tue, Mar 23, 2027 Room Type: 1 Bedroom Family Suite Guest (Age 18+) Mr. Zach Russell Mrs. Meredith Russell",
		BodyHTML:    "<div><p>Hotel Confirmation Number: 20090708</p><p>Order Date:</p><p>December 28, 2026</p><p>Disneyland Hotel</p><p>Check-In:</p><p>Sat, Mar 20, 2027</p><p>Check Out:</p><p>Tue, Mar 23, 2027</p><p>Room Type:</p><p>1 Bedroom Family Suite</p><p>Guest (Age 18+)</p><p>Mr. Zach Russell</p><p>Mrs. Meredith Russell</p></div>",
		Category:    "flight",
		Tags:        []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail hotel: %v", err)
	}

	// Email 2: Southwest flight sent LATER (Dec 30), event_date is EARLIER (2027-03-17) at 8:45 PM.
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID:   "sw-flight@ifly.southwest.com",
		Date:        time.Date(2026, 12, 30, 5, 53, 9, 0, time.UTC),
		From:        `"Southwest Airlines" <southwestairlines@ifly.southwest.com>`,
		Subject:     "Meredith Drew's 03/17 San Diego trip (COU6MM): itinerary.",
		BodyPreview: "Confirmation # COU6MM BOI to SAN.",
		BodyText:    "Confirmation # COU6MM Confirmation date: 12/29/2026 PASSENGER Meredith Drew Russell PASSENGER Zachary Paul Russell Flight 1: Wednesday, 03/17/2027 Est. Travel Time: 2h 10m FLIGHT WN #756 DEPARTS BOI 08:45 PM Boise ARRIVES SAN 09:55 PM San Diego Flight 2: Tuesday, 03/23/2027 Est. Travel Time: 2h 15m FLIGHT WN #3640 DEPARTS SAN 04:35 PM San Diego ARRIVES BOI 07:50 PM Boise",
		BodyHTML:    "<div><p>Confirmation # COU6MM</p><p>Confirmation date: 12/29/2026</p><p>PASSENGER</p><p>Meredith Drew Russell</p><p>PASSENGER</p><p>Zachary Paul Russell</p><p>Flight 1:</p><p>Wednesday, 03/17/2027</p><p>FLIGHT</p><p>WN</p><p>#756</p><p>DEPARTS</p><p>BOI 08:45 PM</p><p>Boise</p><p>ARRIVES</p><p>SAN 09:55 PM</p><p>San Diego</p><p>Flight 2:</p><p>Tuesday, 03/23/2027</p><p>FLIGHT</p><p>WN</p><p>#3640</p><p>DEPARTS</p><p>SAN 04:35 PM</p><p>San Diego</p><p>ARRIVES</p><p>BOI 07:50 PM</p><p>Boise</p></div>",
		Category:    "flight",
		Tags:        []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail flight: %v", err)
	}

	// Email 3: Uber ride on same day as flight (2027-03-17) at 10:15 PM (should sort AFTER 8:45 PM flight).
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID:   "uber-ride@uber.com",
		Date:        time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC),
		From:        "Uber Receipts <noreply@uber.com>",
		Subject:     "Your ride receipt",
		BodyPreview: "Uber ride from SAN Airport to Hotel.",
		BodyText:    "Trip Date: March 17, 2027\nPickup Time: 10:15 PM\nPickup: SAN Airport\nDropoff: Gaslamp Hotel",
		Category:    "other",
		Tags:        []string{"inbox"},
	}); err != nil {
		t.Fatalf("UpsertEmail uber: %v", err)
	}

	for _, id := range []string{"disney-hotel@disneyonline.com", "sw-flight@ifly.southwest.com", "uber-ride@uber.com"} {
		if _, err := s.AssociateEmailTrip(ctx, id, "socal-family-trip"); err != nil {
			t.Fatalf("AssociateEmailTrip(%s): %v", id, err)
		}
	}

	h := handlers.NewTripHandler(s)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/trips/:id/emails", h.ListTripEmails)
	e.GET("/api/v1/trips", h.ListTrips)

	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/trips/socal-family-trip/emails", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var resp struct {
		TripID  string                   `json:"trip_id"`
		Summary *extractor.TripSummary   `json:"summary"`
		Emails  []handlers.TripEmailItem `json:"emails"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode trip emails response: %v", err)
	}

	// Must return 1 row per email (3 total), NOT split round-trip flights into extra rows.
	if len(resp.Emails) != 3 {
		t.Fatalf("expected 3 emails, got %d", len(resp.Emails))
	}

	// Chronological order by event_date + event_time:
	// 1. Flight (2027-03-17 8:45 PM)
	// 2. Uber   (2027-03-17 10:15 PM)
	// 3. Hotel  (2027-03-20)
	gotOrder := []string{resp.Emails[0].MessageID, resp.Emails[1].MessageID, resp.Emails[2].MessageID}
	wantOrder := []string{"sw-flight@ifly.southwest.com", "uber-ride@uber.com", "disney-hotel@disneyonline.com"}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("email order = %v, want %v", gotOrder, wantOrder)
	}

	if resp.Emails[0].Category != "flight" || resp.Emails[0].EventDate != "2027-03-17" || resp.Emails[0].ConfirmationCode != "COU6MM" || resp.Emails[0].DateSource != "extracted" {
		t.Errorf("unexpected flight item: %+v", resp.Emails[0])
	}
	if resp.Emails[1].Category != "transport" || resp.Emails[1].EventDate != "2027-03-17" || resp.Emails[1].EventTime != "10:15 PM" {
		t.Errorf("unexpected uber item: %+v", resp.Emails[1])
	}
	if resp.Emails[2].Category != "hotel" || resp.Emails[2].EventDate != "2027-03-20" || resp.Emails[2].EventEndDate != "2027-03-23" || resp.Emails[2].ConfirmationCode != "20090708" {
		t.Errorf("unexpected hotel item: %+v", resp.Emails[2])
	}

	if resp.Summary == nil {
		t.Fatalf("expected non-nil trip summary")
	}
	if resp.Summary.Route != "BOI ⇄ SAN" {
		t.Errorf("Summary.Route = %q, want BOI ⇄ SAN", resp.Summary.Route)
	}
	if resp.Summary.StartDate != "2027-03-17" || resp.Summary.EndDate != "2027-03-23" || resp.Summary.Nights != 6 {
		t.Errorf("unexpected summary dates: %s..%s (%d nights)", resp.Summary.StartDate, resp.Summary.EndDate, resp.Summary.Nights)
	}
	if resp.Summary.TravelerCount != 2 {
		t.Errorf("Summary.TravelerCount = %d, want 2 (got %v)", resp.Summary.TravelerCount, resp.Summary.Travelers)
	}
	wantCats := []string{"flight", "hotel", "transport"}
	if !reflect.DeepEqual(resp.Summary.Categories, wantCats) {
		t.Errorf("Summary.Categories = %v, want %v", resp.Summary.Categories, wantCats)
	}
}
