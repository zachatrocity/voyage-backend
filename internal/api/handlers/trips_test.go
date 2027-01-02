package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/api/handlers"
	"github.com/zachatrocity/voyage/internal/store"
	"github.com/zachatrocity/voyage/internal/testutil"
)

func newTripHandler(t *testing.T) *handlers.TripHandler {
	t.Helper()
	return handlers.NewTripHandler(openTestStore(t))
}

func TestListTrips_Empty(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/trips", h.ListTrips)

	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/trips", nil)
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusOK)

	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if string(body["trips"]) != "[]" {
		t.Errorf("expected empty trips array, got %s", body["trips"])
	}
}

func TestCreateTrip(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/trips", h.CreateTrip)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/trips", map[string]string{
		"name":       "2026 Caribbean Cruise",
		"date_range": "Jun 18 – Jun 25, 2026",
	})
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusCreated)

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "2026-caribbean-cruise" {
		t.Errorf("id = %v; want 2026-caribbean-cruise", body["id"])
	}
	if body["name"] != "2026 Caribbean Cruise" {
		t.Errorf("name = %v; want 2026 Caribbean Cruise", body["name"])
	}
}

func TestCreateTrip_MissingName(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/trips", h.CreateTrip)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/trips", map[string]string{
		"date_range": "Jun 18 – Jun 25, 2026",
	})
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

func TestCreateTrip_Duplicate(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/trips", h.CreateTrip)

	body := map[string]string{
		"name":       "2026 Caribbean Cruise",
		"date_range": "Jun 18 – Jun 25, 2026",
	}

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/trips", body)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	req, rec = testutil.NewRequest(http.MethodPost, "/api/v1/trips", body)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusConflict)
}

func TestListTrips_AfterCreate(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/trips", h.CreateTrip)
	e.GET("/api/v1/trips", h.ListTrips)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/trips", map[string]string{
		"name":       "2026 Caribbean Cruise",
		"date_range": "Jun 18 – Jun 25, 2026",
	})
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/trips", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var body struct {
		Trips []map[string]interface{} `json:"trips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Trips) != 1 {
		t.Fatalf("expected 1 trip, got %d", len(body.Trips))
	}
	if body.Trips[0]["id"] != "2026-caribbean-cruise" {
		t.Errorf("trip id = %v; want 2026-caribbean-cruise", body.Trips[0]["id"])
	}
}

func TestDeleteTrip(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.POST("/api/v1/trips", h.CreateTrip)
	e.DELETE("/api/v1/trips/:id", h.DeleteTrip)
	e.GET("/api/v1/trips", h.ListTrips)

	req, rec := testutil.NewRequest(http.MethodPost, "/api/v1/trips", map[string]string{
		"name":       "Delete Me",
		"date_range": "Any",
	})
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	req, rec = testutil.NewRequest(http.MethodDelete, "/api/v1/trips/delete-me", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusNoContent)

	req, rec = testutil.NewRequest(http.MethodGet, "/api/v1/trips", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var body struct {
		Trips []map[string]interface{} `json:"trips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Trips) != 0 {
		t.Fatalf("expected 0 trips after delete, got %d", len(body.Trips))
	}
}

func TestDeleteTrip_NotFound(t *testing.T) {
	h := newTripHandler(t)
	e := testutil.NewTestEcho()
	e.DELETE("/api/v1/trips/:id", h.DeleteTrip)

	req, rec := testutil.NewRequest(http.MethodDelete, "/api/v1/trips/does-not-exist", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}

func TestListTrips_SummaryFieldsAndOmitEmpty(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if _, err := s.CreateTrip(ctx, "Empty Trip", ""); err != nil {
		t.Fatalf("CreateTrip empty: %v", err)
	}
	if _, err := s.CreateTrip(ctx, "Miami Cruise", "Jul 10 - Jul 18, 2026"); err != nil {
		t.Fatalf("CreateTrip miami: %v", err)
	}

	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: "out@delta.com",
		Date:      time.Date(2026, 5, 12, 14, 30, 0, 0, time.UTC),
		From:      "Delta Air Lines <noreply@delta.com>",
		Subject:   "Your Delta E-Ticket Confirmation - Flight DL-442 ATL to MIA",
		BodyText:  "Confirmation Code: DL8K92\nPassenger: Alice Smith\nFlight: DL-442\nRoute: Atlanta (ATL) -> Miami (MIA)\nDate: July 10, 2026\nDeparture: 09:15 AM | Arrival: 11:10 AM",
		Category:  "flight",
	}); err != nil {
		t.Fatalf("UpsertEmail out: %v", err)
	}
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: "ret@delta.com",
		Date:      time.Date(2026, 5, 18, 9, 45, 0, 0, time.UTC),
		From:      "Delta Air Lines <noreply@delta.com>",
		Subject:   "Return Flight - Flight DL-819 MIA to ATL",
		BodyText:  "Confirmation Code: DL8K92\nPassenger: Bob Smith\nFlight: DL-819\nRoute: Miami (MIA) -> Atlanta (ATL)\nDate: July 18, 2026\nDeparture: 01:40 PM | Arrival: 03:35 PM",
		Category:  "flight",
	}); err != nil {
		t.Fatalf("UpsertEmail ret: %v", err)
	}
	if err := s.UpsertEmail(ctx, store.EmailInput{
		MessageID: "hotel@marriott.com",
		Date:      time.Date(2026, 5, 14, 18, 5, 0, 0, time.UTC),
		From:      "Marriott Bonvoy <reservations@marriott.com>",
		Subject:   "Hotel Reservation Confirmation",
		BodyText:  "Your stay at Marriott Stanton South Beach is confirmed!\nReservation Number: MB774120\nCheck-In: July 10, 2026\nCheck-Out: July 11, 2026\nRoom Type: Ocean View King",
		Category:  "hotel",
	}); err != nil {
		t.Fatalf("UpsertEmail hotel: %v", err)
	}

	for _, id := range []string{"out@delta.com", "ret@delta.com", "hotel@marriott.com"} {
		if _, err := s.AssociateEmailTrip(ctx, id, "miami-cruise"); err != nil {
			t.Fatalf("AssociateEmailTrip(%s): %v", id, err)
		}
	}

	h := handlers.NewTripHandler(s)
	e := testutil.NewTestEcho()
	e.GET("/api/v1/trips", h.ListTrips)

	req, rec := testutil.NewRequest(http.MethodGet, "/api/v1/trips", nil)
	e.ServeHTTP(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)

	var body struct {
		Trips []map[string]interface{} `json:"trips"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode trips: %v", err)
	}
	if len(body.Trips) != 2 {
		t.Fatalf("expected 2 trips, got %d", len(body.Trips))
	}

	byID := map[string]map[string]interface{}{}
	for _, tr := range body.Trips {
		byID[tr["id"].(string)] = tr
	}

	// Empty trip should omit summary fields cleanly.
	emptyTrip := byID["empty-trip"]
	for _, key := range []string{"route", "traveler_count", "categories", "start_date", "end_date"} {
		if _, exists := emptyTrip[key]; exists {
			t.Errorf("empty trip should omit %q, got %v", key, emptyTrip[key])
		}
	}

	// Populated trip should include route, traveler_count, categories, start_date, end_date.
	miami := byID["miami-cruise"]
	if miami["route"] != "ATL ⇄ MIA" {
		t.Errorf("miami route = %v, want ATL ⇄ MIA", miami["route"])
	}
	if miami["traveler_count"] != float64(2) {
		t.Errorf("miami traveler_count = %v, want 2", miami["traveler_count"])
	}
	if miami["start_date"] != "2026-07-10" || miami["end_date"] != "2026-07-18" {
		t.Errorf("miami dates = %v..%v, want 2026-07-10..2026-07-18", miami["start_date"], miami["end_date"])
	}
	rawCats, ok := miami["categories"].([]interface{})
	if !ok {
		t.Fatalf("miami categories missing or wrong type: %T", miami["categories"])
	}
	gotCats := make([]string, len(rawCats))
	for i, c := range rawCats {
		gotCats[i] = c.(string)
	}
	wantCats := []string{"flight", "hotel"}
	if !reflect.DeepEqual(gotCats, wantCats) {
		t.Errorf("miami categories = %v, want %v", gotCats, wantCats)
	}
}
