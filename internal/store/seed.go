package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zachatrocity/voyage/internal/classifier"
)

// SeedDemoData idempotently populates the store with 7 realistic travel emails
// (flights, hotels, cruise, car rental, and activity) and 2 trips when the
// database currently contains zero emails.
func (s *Store) SeedDemoData(ctx context.Context) error {
	count, err := s.CountEmails(ctx)
	if err != nil {
		return fmt.Errorf("check email count before seeding: %w", err)
	}
	if count > 0 {
		return nil
	}

	type demoTrip struct {
		name      string
		dateRange string
	}
	demoTrips := []demoTrip{
		{name: "Caribbean Cruise 2026", dateRange: "2026-07-10 to 2026-07-18"},
		{name: "Orlando Family Getaway 2026", dateRange: "2026-10-02 to 2026-10-06"},
	}

	tripIDs := make([]string, 0, len(demoTrips))
	for _, dt := range demoTrips {
		rec, err := s.CreateTrip(ctx, dt.name, dt.dateRange)
		if err != nil {
			if strings.Contains(err.Error(), "already exists") {
				// Re-fetch slugged trip ID if it already exists with 0 emails.
				list, listErr := s.ListTrips(ctx)
				if listErr != nil {
					return fmt.Errorf("list existing trips during seed: %w", listErr)
				}
				foundID := ""
				for _, existing := range list {
					if existing.Name == dt.name {
						foundID = existing.ID
						break
					}
				}
				if foundID == "" {
					return fmt.Errorf("seed trip %q: %w", dt.name, err)
				}
				tripIDs = append(tripIDs, foundID)
				continue
			}
			return fmt.Errorf("seed trip %q: %w", dt.name, err)
		}
		tripIDs = append(tripIDs, rec.ID)
	}

	cruiseTripID := tripIDs[0]
	orlandoTripID := tripIDs[1]

	type demoEmail struct {
		input  EmailInput
		tripID string
	}

	emails := []demoEmail{
		{
			tripID: cruiseTripID,
			input: EmailInput{
				MessageID:   "demo-flight-outbound-2026@delta.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1001,
				ThreadID:    "demo-thread-delta-outbound",
				Date:        time.Date(2026, 5, 12, 14, 30, 0, 0, time.UTC),
				From:        "Delta Air Lines <noreply@delta.com>",
				Subject:     "Your Delta E-Ticket Confirmation - Flight DL-442 ATL to MIA",
				BodyPreview: "Confirmation #DL8K92. Departing Atlanta (ATL) on Jul 10, 2026 at 09:15 AM, arriving Miami (MIA) at 11:10 AM.",
				BodyText: "Thank you for flying Delta Air Lines.\n\n" +
					"Confirmation Code: DL8K92\n" +
					"Flight: DL-442\n" +
					"Route: Atlanta (ATL) -> Miami (MIA)\n" +
					"Date: July 10, 2026\n" +
					"Departure: 09:15 AM | Arrival: 11:10 AM\n" +
					"Seat: 14A (Main Cabin)\n" +
					"Your e-ticket receipt is attached for check-in.",
				BodyHTML: "<div><h2>Delta Air Lines E-Ticket Confirmation</h2>" +
					"<p><strong>Confirmation Code:</strong> DL8K92</p>" +
					"<p><strong>Flight:</strong> DL-442 &mdash; Atlanta (ATL) to Miami (MIA)</p>" +
					"<p><strong>Date:</strong> July 10, 2026 &bull; 09:15 AM &ndash; 11:10 AM</p>" +
					"<p>Seat 14A &bull; Main Cabin</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: cruiseTripID,
			input: EmailInput{
				MessageID:   "demo-hotel-miami-2026@marriott.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1002,
				ThreadID:    "demo-thread-marriott-miami",
				Date:        time.Date(2026, 5, 14, 18, 5, 0, 0, time.UTC),
				From:        "Marriott Bonvoy <reservations@marriott.com>",
				Subject:     "Hotel Reservation Confirmation - Miami Beach Marriott Check-In Jul 10",
				BodyPreview: "Reservation #MB774120 at Marriott Stanton South Beach. Check-in July 10, 2026, check-out July 11, 2026.",
				BodyText: "Your stay at Marriott Stanton South Beach is confirmed!\n\n" +
					"Reservation Number: MB774120\n" +
					"Check-In: Friday, July 10, 2026 (4:00 PM)\n" +
					"Check-Out: Saturday, July 11, 2026 (11:00 AM)\n" +
					"Room Type: Ocean View King Guestroom\n" +
					"Address: 161 Ocean Drive, Miami Beach, FL 33139",
				BodyHTML: "<div><h2>Marriott Bonvoy Reservation Confirmed</h2>" +
					"<p><strong>Property:</strong> Marriott Stanton South Beach</p>" +
					"<p><strong>Reservation #:</strong> MB774120</p>" +
					"<p><strong>Check-In:</strong> July 10, 2026 &bull; <strong>Check-Out:</strong> July 11, 2026</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: cruiseTripID,
			input: EmailInput{
				MessageID:   "demo-cruise-rccl-2026@royalcaribbean.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1003,
				ThreadID:    "demo-thread-rccl-cruise",
				Date:        time.Date(2026, 5, 16, 11, 20, 0, 0, time.UTC),
				From:        "Royal Caribbean <noreply@royalcaribbean.com>",
				Subject:     "Cruise Embarkation & Stateroom Confirmation - Icon of the Seas",
				BodyPreview: "Booking #RC905412 for 7-Night Eastern Caribbean Sailing departing PortMiami on July 11, 2026. Stateroom 9244.",
				BodyText: "Get ready to set sail aboard Icon of the Seas!\n\n" +
					"Booking Reference: RC905412\n" +
					"Ship: Icon of the Seas\n" +
					"Embarkation Port: PortMiami, Terminal A\n" +
					"Sailing Dates: July 11, 2026 - July 18, 2026\n" +
					"Stateroom: Deck 9, Ocean View Balcony #9244\n" +
					"Ports of Call: St. Maarten, St. Thomas, Perfect Day at CocoCay",
				BodyHTML: "<div><h2>Royal Caribbean Sailing Confirmation</h2>" +
					"<p><strong>Ship:</strong> Icon of the Seas</p>" +
					"<p><strong>Booking #:</strong> RC905412</p>" +
					"<p><strong>Embarkation:</strong> PortMiami, July 11, 2026 &bull; Stateroom #9244</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: cruiseTripID,
			input: EmailInput{
				MessageID:   "demo-flight-return-2026@delta.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1004,
				ThreadID:    "demo-thread-delta-return",
				Date:        time.Date(2026, 5, 18, 9, 45, 0, 0, time.UTC),
				From:        "Delta Air Lines <noreply@delta.com>",
				Subject:     "Return Flight Boarding Itinerary - Flight DL-819 MIA to ATL",
				BodyPreview: "Confirmation #DL8K92. Return flight DL-819 departing Miami (MIA) on Jul 18, 2026 at 01:40 PM.",
				BodyText: "Your return flight details are confirmed.\n\n" +
					"Confirmation Code: DL8K92\n" +
					"Flight: DL-819\n" +
					"Route: Miami (MIA) -> Atlanta (ATL)\n" +
					"Date: July 18, 2026\n" +
					"Departure: 01:40 PM | Arrival: 03:35 PM\n" +
					"Boarding opens 40 minutes prior to departure.",
				BodyHTML: "<div><h2>Delta Return Flight Itinerary</h2>" +
					"<p><strong>Flight:</strong> DL-819 &mdash; Miami (MIA) to Atlanta (ATL)</p>" +
					"<p><strong>Date:</strong> July 18, 2026 &bull; 01:40 PM &ndash; 03:35 PM</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: orlandoTripID,
			input: EmailInput{
				MessageID:   "demo-hotel-orlando-2026@hilton.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1005,
				ThreadID:    "demo-thread-hilton-orlando",
				Date:        time.Date(2026, 8, 10, 16, 0, 0, 0, time.UTC),
				From:        "Hilton Honors <confirmations@hilton.com>",
				Subject:     "Your Resort Reservation at Hilton Orlando - Stay Oct 2 to Oct 6",
				BodyPreview: "Confirmation #HH331984 at Hilton Orlando Resort. Check-in October 2, 2026, check-out October 6, 2026.",
				BodyText: "We look forward to welcoming you to Hilton Orlando!\n\n" +
					"Confirmation Number: HH331984\n" +
					"Check-In: October 2, 2026\n" +
					"Check-Out: October 6, 2026\n" +
					"Room: Two Queen Beds Pool View\n" +
					"Address: 6001 Destination Parkway, Orlando, FL 32819",
				BodyHTML: "<div><h2>Hilton Orlando Reservation Confirmed</h2>" +
					"<p><strong>Confirmation #:</strong> HH331984</p>" +
					"<p><strong>Stay:</strong> October 2 &ndash; October 6, 2026</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: orlandoTripID,
			input: EmailInput{
				MessageID:   "demo-car-hertz-2026@hertz.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1006,
				ThreadID:    "demo-thread-hertz-mco",
				Date:        time.Date(2026, 8, 12, 12, 15, 0, 0, time.UTC),
				From:        "Hertz Reservations <noreply@hertz.com>",
				Subject:     "Hertz Car Rental Confirmation - Vehicle Pick-Up at Orlando Airport (MCO)",
				BodyPreview: "Reservation #HZ558210 for Midsize SUV pick-up at Orlando International Airport on Oct 2, 2026.",
				BodyText: "Your Hertz vehicle rental is confirmed.\n\n" +
					"Reservation Number: HZ558210\n" +
					"Pick-Up Location: Orlando International Airport (MCO)\n" +
					"Pick-Up Time: October 2, 2026 at 11:30 AM\n" +
					"Return Time: October 6, 2026 at 04:00 PM\n" +
					"Vehicle Class: Midsize SUV (Nissan Rogue or similar)",
				BodyHTML: "<div><h2>Hertz Car Rental Confirmed</h2>" +
					"<p><strong>Reservation #:</strong> HZ558210</p>" +
					"<p><strong>Pick-Up:</strong> Orlando Airport (MCO) &bull; October 2, 2026</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
		{
			tripID: orlandoTripID,
			input: EmailInput{
				MessageID:   "demo-activity-universal-2026@universalorlando.com",
				AccountID:   "demo",
				Folder:      "INBOX",
				UID:         1007,
				ThreadID:    "demo-thread-universal-tickets",
				Date:        time.Date(2026, 8, 15, 19, 10, 0, 0, time.UTC),
				From:        "Universal Orlando <tickets@universalorlando.com>",
				Subject:     "Your Park Admission Tickets - Universal Orlando 2-Park Explorer",
				BodyPreview: "Order #UO619204 for 2-Park Park-to-Park admission tickets valid October 3-5, 2026.",
				BodyText: "Your Universal Orlando Resort park tickets are ready!\n\n" +
					"Order Number: UO619204\n" +
					"Ticket Type: 2-Park Park-to-Park Admission (3 Days)\n" +
					"Valid Dates: October 3 - October 5, 2026\n" +
					"Present the mobile barcode at the park entrance gate for admission.",
				BodyHTML: "<div><h2>Universal Orlando Park Tickets</h2>" +
					"<p><strong>Order #:</strong> UO619204</p>" +
					"<p><strong>Tickets:</strong> 2-Park Park-to-Park Admission (Oct 3&ndash;5, 2026)</p></div>",
				Tags: []string{"inbox", "travel", "demo"},
			},
		},
	}

	for _, item := range emails {
		in := item.input
		in.Category = string(classifier.DetectCategory(in.Subject, in.From))
		if err := s.UpsertEmail(ctx, in); err != nil {
			return fmt.Errorf("seed email %q: %w", in.MessageID, err)
		}
		if item.tripID != "" {
			if _, err := s.AssociateEmailTrip(ctx, in.MessageID, item.tripID); err != nil {
				return fmt.Errorf("associate seeded email %q with trip %q: %w", in.MessageID, item.tripID, err)
			}
		}
	}

	return nil
}
