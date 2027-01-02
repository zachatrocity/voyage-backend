package extractor_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/zachatrocity/voyage/internal/extractor"
)

func TestExtract_SouthwestRoundTrip(t *testing.T) {
	in := extractor.Input{
		Subject:  "Meredith Drew's 03/17 San Diego trip (COU6MM): itinerary.",
		From:     `"Southwest Airlines" <southwestairlines@ifly.southwest.com>`,
		SentDate: time.Date(2026, 12, 30, 5, 53, 9, 0, time.UTC),
		Category: "flight",
		BodyText: `Southwest Airlines Hello Friends, Below you'll find this trip's itinerary. March 17 - March 23 BOI SAN Boise to San Diego Confirmation # COU6MM Confirmation date: 12/29/2026 PASSENGER Meredith Drew Russell PASSENGER Zachary Paul Russell PASSENGER Cohen Russell PASSENGER Macklin Russell PASSENGER Ella Russell PASSENGER Maeve Russell Your itinerary Flight 1: Wednesday, 03/17/2027 Est. Travel Time: 2h 10m FLIGHT WN #756 DEPARTS BOI 08:45 PM Boise ARRIVES SAN 09:55 PM San Diego Flight 2: Tuesday, 03/23/2027 Est. Travel Time: 2h 15m FLIGHT WN #3640 DEPARTS SAN 04:35 PM San Diego ARRIVES BOI 07:50 PM Boise Book hotel Book car © Copyright 2026 Southwest Airlines Co.`,
		BodyHTML: `<div>
			<p>March 17</p><p>- March 23</p>
			<p>Confirmation # COU6MM</p>
			<p>Confirmation date: 12/29/2026</p>
			<table>
				<tr><td>PASSENGER</td><td>Meredith Drew Russell</td></tr>
				<tr><td>PASSENGER</td><td>Zachary Paul Russell</td></tr>
				<tr><td>PASSENGER</td><td>Cohen Russell</td></tr>
				<tr><td>PASSENGER</td><td>Macklin Russell</td></tr>
				<tr><td>PASSENGER</td><td>Ella Russell</td></tr>
				<tr><td>PASSENGER</td><td>Maeve Russell</td></tr>
			</table>
			<div>Flight 1:</div>
			<div>Wednesday, 03/17/2027</div>
			<div>Est. Travel Time: 2h 10m</div>
			<div>FLIGHT</div><div>WN</div><div>#756</div>
			<div>DEPARTS</div><div>BOI 08:45 PM</div><div>Boise</div>
			<div>ARRIVES</div><div>SAN 09:55 PM</div><div>San Diego</div>
			<div>Flight 2:</div>
			<div>Tuesday, 03/23/2027</div>
			<div>Est. Travel Time: 2h 15m</div>
			<div>FLIGHT</div><div>WN</div><div>#3640</div>
			<div>DEPARTS</div><div>SAN 04:35 PM</div><div>San Diego</div>
			<div>ARRIVES</div><div>BOI 07:50 PM</div><div>Boise</div>
			<p>© Copyright 2026 Southwest Airlines Co.</p>
		</div>`,
	}

	got := extractor.Extract(in)

	if got.EventDate != "2027-03-17" {
		t.Errorf("EventDate = %q, want 2027-03-17 (must not use confirmation date 12/29/2026)", got.EventDate)
	}
	if got.EventEndDate != "2027-03-23" {
		t.Errorf("EventEndDate = %q, want 2027-03-23", got.EventEndDate)
	}
	if got.EventTime != "8:45 PM" {
		t.Errorf("EventTime = %q, want 8:45 PM", got.EventTime)
	}
	if got.DateSource != "extracted" {
		t.Errorf("DateSource = %q, want extracted", got.DateSource)
	}
	if got.CategoryHint != "flight" {
		t.Errorf("CategoryHint = %q, want flight", got.CategoryHint)
	}
	if got.ConfirmationCode != "COU6MM" {
		t.Errorf("ConfirmationCode = %q, want COU6MM", got.ConfirmationCode)
	}
	if got.Provider != "Southwest Airlines" {
		t.Errorf("Provider = %q, want Southwest Airlines", got.Provider)
	}
	if got.Title != "BOI ⇄ SAN" {
		t.Errorf("Title = %q, want BOI ⇄ SAN", got.Title)
	}

	wantTravelers := []string{
		"Meredith Drew Russell",
		"Zachary Paul Russell",
		"Cohen Russell",
		"Macklin Russell",
		"Ella Russell",
		"Maeve Russell",
	}
	if !reflect.DeepEqual(got.Travelers, wantTravelers) {
		t.Errorf("Travelers = %v, want %v", got.Travelers, wantTravelers)
	}

	if len(got.Flights) != 2 {
		t.Fatalf("len(Flights) = %d, want 2: %+v", len(got.Flights), got.Flights)
	}
	f1 := got.Flights[0]
	if f1.FlightNumber != "WN 756" || f1.DepartureAirport != "BOI" || f1.DepartureCity != "Boise" ||
		f1.ArrivalAirport != "SAN" || f1.ArrivalCity != "San Diego" || f1.DepartureDate != "2027-03-17" ||
		f1.DepartureTime != "8:45 PM" || f1.ArrivalTime != "9:55 PM" || f1.Duration != "2h 10m" {
		t.Errorf("unexpected leg 1: %+v", f1)
	}
	f2 := got.Flights[1]
	if f2.FlightNumber != "WN 3640" || f2.DepartureAirport != "SAN" || f2.DepartureCity != "San Diego" ||
		f2.ArrivalAirport != "BOI" || f2.ArrivalCity != "Boise" || f2.DepartureDate != "2027-03-23" ||
		f2.DepartureTime != "4:35 PM" || f2.ArrivalTime != "7:50 PM" || f2.Duration != "2h 15m" {
		t.Errorf("unexpected leg 2: %+v", f2)
	}
}

func TestExtract_DisneylandHotelConfirmation(t *testing.T) {
	in := extractor.Input{
		Subject:  "Disneyland Confirmation (#20090708)",
		From:     `"Disneyland Reservations" <dlr.guest.mail@disneyonline.com>`,
		SentDate: time.Date(2026, 12, 30, 6, 53, 4, 0, time.UTC),
		Category: "activity", // Initial domain category should be refined to hotel
		BodyText: `Thank You. Your Order Is Confirmed. Hotel Confirmation Number: 20090708 Order Date: December 29, 2026 Cast Member Holiday Room Offer Disneyland Hotel Check-In: Sat, Mar 20, 2027 Check Out: Tue, Mar 23, 2027 Room Type: 1 Bedroom Family Suite Guest (Age 18+) Mr. Zach Russell Mrs. Meredith Russell Guest (Age 8) Mr. Cohen Russell Guest (Age 5) Mr. Macklin Russell Contact Info Primary Contact: Zach Russell Due at Check-In (Mar 20, 2027) $1,289.81 Terms and Conditions`,
		BodyHTML: `<div>
			<p>Thank You. Your Order Is Confirmed.</p>
			<p>Hotel Confirmation Number: 20090708</p>
			<div>Order Date:</div><div>December 29, 2026</div>
			<div>Cast Member Holiday Room Offer</div>
			<div>Disneyland Hotel</div>
			<div>Check-In:</div><div>Sat, Mar 20, 2027</div>
			<div>Check Out:</div><div>Tue, Mar 23, 2027</div>
			<div>Room Type:</div><div>1 Bedroom Family Suite</div>
			<table>
				<tr><th>Guest (Age 18+)</th></tr>
				<tr><th><p>
					&nbsp;&nbsp;Mr.
					Zach
					Russell
				</p></th></tr>
				<tr><th><p>
					&nbsp;&nbsp;Mrs.
					Meredith
					Russell
				</p></th></tr>
				<tr><th>Guest (Age 8)</th></tr>
				<tr><th><p>Mr. Cohen Russell</p></th></tr>
				<tr><th>Guest (Age 5)</th></tr>
				<tr><th><p>Mr. Macklin Russell</p></th></tr>
			</table>
			<div>Primary Contact: Zach Russell</div>
			<div>Terms and Conditions</div>
			<div>DISNEYLAND RESORT – 2027 TERMS AND CONDITIONS</div>
		</div>`,
	}

	got := extractor.Extract(in)

	if got.CategoryHint != "hotel" {
		t.Errorf("CategoryHint = %q, want hotel", got.CategoryHint)
	}
	if got.ConfirmationCode != "20090708" {
		t.Errorf("ConfirmationCode = %q, want 20090708", got.ConfirmationCode)
	}
	if got.EventDate != "2027-03-20" {
		t.Errorf("EventDate = %q, want 2027-03-20 (must ignore Order Date December 29, 2026)", got.EventDate)
	}
	if got.EventEndDate != "2027-03-23" {
		t.Errorf("EventEndDate = %q, want 2027-03-23", got.EventEndDate)
	}
	if got.DateSource != "extracted" {
		t.Errorf("DateSource = %q, want extracted", got.DateSource)
	}
	if got.Hotel == nil {
		t.Fatalf("expected non-nil Hotel details")
	}
	if got.Hotel.PropertyName != "Disneyland Hotel" {
		t.Errorf("PropertyName = %q, want Disneyland Hotel", got.Hotel.PropertyName)
	}
	if got.Hotel.Nights != 3 {
		t.Errorf("Nights = %d, want 3", got.Hotel.Nights)
	}
	if got.Hotel.RoomType != "1 Bedroom Family Suite" {
		t.Errorf("RoomType = %q, want 1 Bedroom Family Suite", got.Hotel.RoomType)
	}

	wantTravelers := []string{"Zach Russell", "Meredith Russell", "Cohen Russell", "Macklin Russell"}
	if !reflect.DeepEqual(got.Travelers, wantTravelers) {
		t.Errorf("Travelers = %v, want %v", got.Travelers, wantTravelers)
	}
}

func TestExtract_AllSeedEmails(t *testing.T) {
	t.Run("Delta outbound", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 5, 12, 14, 30, 0, 0, time.UTC),
			From:     "Delta Air Lines <noreply@delta.com>",
			Subject:  "Your Delta E-Ticket Confirmation - Flight DL-442 ATL to MIA",
			Category: "flight",
			BodyText: "Thank you for flying Delta Air Lines.\n\n" +
				"Confirmation Code: DL8K92\n" +
				"Flight: DL-442\n" +
				"Route: Atlanta (ATL) -> Miami (MIA)\n" +
				"Date: July 10, 2026\n" +
				"Departure: 09:15 AM | Arrival: 11:10 AM\n" +
				"Seat: 14A (Main Cabin)\n",
		})
		if got.EventDate != "2026-07-10" || got.EventTime != "9:15 AM" || got.ConfirmationCode != "DL8K92" {
			t.Fatalf("unexpected delta outbound details: %+v", got)
		}
		if len(got.Flights) != 1 {
			t.Fatalf("expected 1 flight, got %d", len(got.Flights))
		}
		f := got.Flights[0]
		if f.FlightNumber != "DL-442" || f.DepartureAirport != "ATL" || f.ArrivalAirport != "MIA" ||
			f.DepartureCity != "Atlanta" || f.ArrivalCity != "Miami" || f.Seat != "14A" {
			t.Errorf("unexpected flight segment: %+v", f)
		}
	})

	t.Run("Delta return", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 5, 18, 9, 45, 0, 0, time.UTC),
			From:     "Delta Air Lines <noreply@delta.com>",
			Subject:  "Return Flight Boarding Itinerary - Flight DL-819 MIA to ATL",
			Category: "flight",
			BodyText: "Your return flight details are confirmed.\n\n" +
				"Confirmation Code: DL8K92\n" +
				"Flight: DL-819\n" +
				"Route: Miami (MIA) -> Atlanta (ATL)\n" +
				"Date: July 18, 2026\n" +
				"Departure: 01:40 PM | Arrival: 03:35 PM\n",
		})
		if got.EventDate != "2026-07-18" || got.EventTime != "1:40 PM" || got.ConfirmationCode != "DL8K92" {
			t.Fatalf("unexpected delta return details: %+v", got)
		}
		if len(got.Flights) != 1 || got.Flights[0].FlightNumber != "DL-819" ||
			got.Flights[0].DepartureAirport != "MIA" || got.Flights[0].ArrivalAirport != "ATL" {
			t.Errorf("unexpected return flight: %+v", got.Flights)
		}
	})

	t.Run("Marriott Miami", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 5, 14, 18, 5, 0, 0, time.UTC),
			From:     "Marriott Bonvoy <reservations@marriott.com>",
			Subject:  "Hotel Reservation Confirmation - Miami Beach Marriott Check-In Jul 10",
			Category: "hotel",
			BodyText: "Your stay at Marriott Stanton South Beach is confirmed!\n\n" +
				"Reservation Number: MB774120\n" +
				"Check-In: Friday, July 10, 2026 (4:00 PM)\n" +
				"Check-Out: Saturday, July 11, 2026 (11:00 AM)\n" +
				"Room Type: Ocean View King Guestroom\n" +
				"Address: 161 Ocean Drive, Miami Beach, FL 33139",
		})
		if got.EventDate != "2026-07-10" || got.EventEndDate != "2026-07-11" || got.EventTime != "4:00 PM" ||
			got.ConfirmationCode != "MB774120" || got.Hotel == nil {
			t.Fatalf("unexpected marriott details: %+v", got)
		}
		if got.Hotel.PropertyName != "Marriott Stanton South Beach" || got.Hotel.Nights != 1 ||
			got.Hotel.RoomType != "Ocean View King Guestroom" || got.Hotel.Address != "161 Ocean Drive, Miami Beach, FL 33139" {
			t.Errorf("unexpected marriott hotel struct: %+v", got.Hotel)
		}
	})

	t.Run("Royal Caribbean cruise", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 5, 16, 11, 20, 0, 0, time.UTC),
			From:     "Royal Caribbean <noreply@royalcaribbean.com>",
			Subject:  "Cruise Embarkation & Stateroom Confirmation - Icon of the Seas",
			Category: "cruise",
			BodyText: "Get ready to set sail aboard Icon of the Seas!\n\n" +
				"Booking Reference: RC905412\n" +
				"Ship: Icon of the Seas\n" +
				"Embarkation Port: PortMiami, Terminal A\n" +
				"Sailing Dates: July 11, 2026 - July 18, 2026\n" +
				"Stateroom: Deck 9, Ocean View Balcony #9244\n",
		})
		if got.EventDate != "2026-07-11" || got.EventEndDate != "2026-07-18" || got.ConfirmationCode != "RC905412" || got.Cruise == nil {
			t.Fatalf("unexpected cruise details: %+v", got)
		}
		if got.Cruise.ShipName != "Icon of the Seas" || got.Cruise.CruiseLine != "Royal Caribbean" ||
			got.Cruise.EmbarkationPort != "PortMiami, Terminal A" || got.Cruise.Stateroom != "Deck 9, Ocean View Balcony #9244" {
			t.Errorf("unexpected cruise struct: %+v", got.Cruise)
		}
	})

	t.Run("Hilton Orlando", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 8, 10, 16, 0, 0, 0, time.UTC),
			From:     "Hilton Honors <confirmations@hilton.com>",
			Subject:  "Your Resort Reservation at Hilton Orlando - Stay Oct 2 to Oct 6",
			Category: "hotel",
			BodyText: "We look forward to welcoming you to Hilton Orlando!\n\n" +
				"Confirmation Number: HH331984\n" +
				"Check-In: October 2, 2026\n" +
				"Check-Out: October 6, 2026\n" +
				"Room: Two Queen Beds Pool View\n" +
				"Address: 6001 Destination Parkway, Orlando, FL 32819",
		})
		if got.EventDate != "2026-10-02" || got.EventEndDate != "2026-10-06" || got.ConfirmationCode != "HH331984" || got.Hotel == nil {
			t.Fatalf("unexpected hilton details: %+v", got)
		}
		if got.Hotel.PropertyName != "Hilton Orlando" || got.Hotel.Nights != 4 || got.Hotel.RoomType != "Two Queen Beds Pool View" {
			t.Errorf("unexpected hilton struct: %+v", got.Hotel)
		}
	})

	t.Run("Hertz car rental", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 8, 12, 12, 15, 0, 0, time.UTC),
			From:     "Hertz Reservations <noreply@hertz.com>",
			Subject:  "Hertz Car Rental Confirmation - Vehicle Pick-Up at Orlando Airport (MCO)",
			Category: "car_rental",
			BodyText: "Your Hertz vehicle rental is confirmed.\n\n" +
				"Reservation Number: HZ558210\n" +
				"Pick-Up Location: Orlando International Airport (MCO)\n" +
				"Pick-Up Time: October 2, 2026 at 11:30 AM\n" +
				"Return Time: October 6, 2026 at 04:00 PM\n" +
				"Vehicle Class: Midsize SUV (Nissan Rogue or similar)",
		})
		if got.EventDate != "2026-10-02" || got.EventEndDate != "2026-10-06" || got.EventTime != "11:30 AM" ||
			got.ConfirmationCode != "HZ558210" || got.CarRental == nil {
			t.Fatalf("unexpected hertz details: %+v", got)
		}
		if got.CarRental.Company != "Hertz" || got.CarRental.PickupLocation != "Orlando International Airport (MCO)" ||
			got.CarRental.ReturnTime != "4:00 PM" || got.CarRental.VehicleClass != "Midsize SUV (Nissan Rogue or similar)" {
			t.Errorf("unexpected car rental struct: %+v", got.CarRental)
		}
	})

	t.Run("Universal Orlando tickets", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2026, 8, 15, 19, 10, 0, 0, time.UTC),
			From:     "Universal Orlando <tickets@universalorlando.com>",
			Subject:  "Your Park Admission Tickets - Universal Orlando 2-Park Explorer",
			Category: "activity",
			BodyText: "Your Universal Orlando Resort park tickets are ready!\n\n" +
				"Order Number: UO619204\n" +
				"Ticket Type: 2-Park Park-to-Park Admission (3 Days)\n" +
				"Valid Dates: October 3 - October 5, 2026\n" +
				"Present the mobile barcode at the park entrance gate for admission.",
		})
		if got.EventDate != "2026-10-03" || got.EventEndDate != "2026-10-05" || got.ConfirmationCode != "UO619204" || got.Activity == nil {
			t.Fatalf("unexpected universal details: %+v", got)
		}
		if got.Activity.TicketType != "2-Park Park-to-Park Admission (3 Days)" || got.Activity.Venue != "Universal Orlando" {
			t.Errorf("unexpected activity struct: %+v", got.Activity)
		}
	})
}

func TestExtract_TransportUberAndAmtrak(t *testing.T) {
	t.Run("Uber rideshare receipt", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2027, 3, 18, 5, 0, 0, 0, time.UTC),
			From:     "Uber Receipts <noreply@uber.com>",
			Subject:  "Your Wednesday evening trip with Uber",
			Category: "transport",
			BodyText: "Thanks for riding with Uber\n" +
				"Trip Date: March 17, 2027\n" +
				"Pickup Time: 10:15 PM\n" +
				"Pickup: San Diego International Airport (SAN)\n" +
				"Dropoff: Gaslamp Quarter Hotel, San Diego\n" +
				"Total: $28.40",
		})
		if got.CategoryHint != "transport" {
			t.Errorf("CategoryHint = %q, want transport", got.CategoryHint)
		}
		if got.EventDate != "2027-03-17" || got.EventTime != "10:15 PM" {
			t.Errorf("unexpected date/time: %s %s", got.EventDate, got.EventTime)
		}
		if got.Transport == nil || got.Transport.Provider != "Uber" || got.Transport.Mode != "rideshare" {
			t.Fatalf("unexpected transport struct: %+v", got.Transport)
		}
		if got.Transport.PickupLocation != "San Diego International Airport (SAN)" ||
			got.Transport.DropoffLocation != "Gaslamp Quarter Hotel, San Diego" {
			t.Errorf("unexpected pickup/dropoff: %+v", got.Transport)
		}
	})

	t.Run("Amtrak train ticket", func(t *testing.T) {
		got := extractor.Extract(extractor.Input{
			SentDate: time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC),
			From:     "Amtrak <etickets@amtrak.com>",
			Subject:  "Amtrak eTicket and Receipt - Pacific Surfliner",
			Category: "transport",
			BodyText: "Reservation Number: AM94821B\n" +
				"Passenger: Zach Russell\n" +
				"Departure Date: March 20, 2027\n" +
				"Departure Time: 10:05 AM\n" +
				"Departure Station: San Diego Santa Fe Depot\n" +
				"Arrival Station: Anaheim Regional Transportation Intermodal Center\n",
		})
		if got.CategoryHint != "transport" || got.ConfirmationCode != "AM94821B" {
			t.Fatalf("unexpected amtrak meta: %+v", got)
		}
		if got.EventDate != "2027-03-20" || got.EventTime != "10:05 AM" {
			t.Errorf("unexpected amtrak date/time: %s %s", got.EventDate, got.EventTime)
		}
		if got.Transport == nil || got.Transport.Provider != "Amtrak" || got.Transport.Mode != "train" {
			t.Fatalf("unexpected amtrak transport: %+v", got.Transport)
		}
		if got.Transport.PickupLocation != "San Diego Santa Fe Depot" ||
			got.Transport.DropoffLocation != "Anaheim Regional Transportation Intermodal Center" {
			t.Errorf("unexpected stations: %+v", got.Transport)
		}
	})
}

func TestBuildTripSummary_MultiEmailAndTravelerDedup(t *testing.T) {
	items := []extractor.TripEmailSummaryInput{
		{
			MessageID: "msg-flight",
			Category:  "flight",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-17",
				EventEndDate:     "2027-03-23",
				DateSource:       "extracted",
				CategoryHint:     "flight",
				ConfirmationCode: "COU6MM",
				Provider:         "Southwest Airlines",
				Title:            "BOI ⇄ SAN",
				Travelers:        []string{"Meredith Drew Russell", "Zachary Paul Russell", "Cohen Russell", "Macklin Russell", "Ella Russell", "Maeve Russell"},
				Flights: []extractor.FlightSegment{
					{FlightNumber: "WN 756", Airline: "Southwest Airlines", DepartureAirport: "BOI", DepartureCity: "Boise", ArrivalAirport: "SAN", ArrivalCity: "San Diego", DepartureDate: "2027-03-17", DepartureTime: "8:45 PM"},
					{FlightNumber: "WN 3640", Airline: "Southwest Airlines", DepartureAirport: "SAN", DepartureCity: "San Diego", ArrivalAirport: "BOI", ArrivalCity: "Boise", DepartureDate: "2027-03-23", DepartureTime: "4:35 PM"},
				},
			},
		},
		{
			MessageID: "msg-uber-1",
			Category:  "transport",
			Details: extractor.TravelDetails{
				EventDate:    "2027-03-17",
				DateSource:   "extracted",
				CategoryHint: "transport",
				Provider:     "Uber",
				Transport:    &extractor.TransportDetails{Provider: "Uber", Mode: "rideshare", Date: "2027-03-17", PickupLocation: "SAN Airport", DropoffLocation: "San Diego Hotel"},
			},
		},
		{
			MessageID: "msg-car",
			Category:  "car_rental",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-18",
				EventEndDate:     "2027-03-20",
				DateSource:       "extracted",
				CategoryHint:     "car_rental",
				ConfirmationCode: "HZ991122",
				Provider:         "Hertz",
				Travelers:        []string{"Zach Russell"},
				CarRental:        &extractor.CarRentalDetails{Company: "Hertz", PickupDate: "2027-03-18", ReturnDate: "2027-03-20"},
			},
		},
		{
			MessageID: "msg-amtrak",
			Category:  "transport",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-20",
				DateSource:       "extracted",
				CategoryHint:     "transport",
				ConfirmationCode: "AM94821B",
				Provider:         "Amtrak",
				Travelers:        []string{"Zach Russell", "Meredith Russell"},
				Transport:        &extractor.TransportDetails{Provider: "Amtrak", Mode: "train", Date: "2027-03-20"},
			},
		},
		{
			MessageID: "msg-hotel",
			Category:  "hotel",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-20",
				EventEndDate:     "2027-03-23",
				DateSource:       "extracted",
				CategoryHint:     "hotel",
				ConfirmationCode: "20090708",
				Provider:         "Disneyland Hotel",
				Title:            "Disneyland Hotel",
				Travelers:        []string{"Zach Russell", "Meredith Russell", "Cohen Russell", "Macklin Russell"},
				Hotel:            &extractor.HotelDetails{PropertyName: "Disneyland Hotel", CheckInDate: "2027-03-20", CheckOutDate: "2027-03-23", Nights: 3},
			},
		},
		{
			MessageID: "msg-activity",
			Category:  "activity",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-21",
				EventEndDate:     "2027-03-22",
				DateSource:       "extracted",
				CategoryHint:     "activity",
				ConfirmationCode: "DLPARK99",
				Provider:         "Disneyland Resort",
				Activity:         &extractor.ActivityDetails{Name: "2-Day Park Hopper", Date: "2027-03-21", EndDate: "2027-03-22"},
			},
		},
		{
			MessageID: "msg-duplicate-conf",
			Category:  "flight",
			Details: extractor.TravelDetails{
				EventDate:        "2027-03-17",
				DateSource:       "extracted",
				CategoryHint:     "flight",
				ConfirmationCode: "COU6MM", // Duplicate confirmation should be deduplicated
			},
		},
	}

	summary := extractor.BuildTripSummary(items)

	if summary.Route != "BOI ⇄ SAN" {
		t.Errorf("Route = %q, want BOI ⇄ SAN", summary.Route)
	}
	if summary.OriginCode != "BOI" || summary.OriginCity != "Boise" || summary.DestCode != "SAN" || summary.DestCity != "San Diego" {
		t.Errorf("unexpected origin/dest: %+v", summary)
	}
	if summary.AirlineSummary != "Southwest Airlines" {
		t.Errorf("AirlineSummary = %q, want Southwest Airlines", summary.AirlineSummary)
	}
	if summary.StartDate != "2027-03-17" || summary.EndDate != "2027-03-23" || summary.Nights != 6 {
		t.Errorf("unexpected date span: %s..%s (%d nights)", summary.StartDate, summary.EndDate, summary.Nights)
	}
	if summary.TravelerCount != 6 {
		t.Errorf("TravelerCount = %d, want 6 (got %v)", summary.TravelerCount, summary.Travelers)
	}
	wantCats := []string{"flight", "hotel", "car_rental", "transport", "activity"}
	if !reflect.DeepEqual(summary.Categories, wantCats) {
		t.Errorf("Categories = %v, want %v", summary.Categories, wantCats)
	}
	if len(summary.Confirmations) != 5 {
		t.Errorf("len(Confirmations) = %d, want 5 (deduplicated): %+v", len(summary.Confirmations), summary.Confirmations)
	}
	if len(summary.Flights) != 2 || len(summary.Stays) != 1 || len(summary.CarRentals) != 1 ||
		len(summary.Activities) != 1 || len(summary.Transports) != 2 {
		t.Errorf("unexpected aggregated slice counts: flights=%d stays=%d cars=%d activities=%d transports=%d",
			len(summary.Flights), len(summary.Stays), len(summary.CarRentals), len(summary.Activities), len(summary.Transports))
	}
}

func TestExtract_FallbackAndIgnoredBookingDates(t *testing.T) {
	got := extractor.Extract(extractor.Input{
		Subject:  "Payment Confirmation",
		From:     "CustomerService@intgas.com",
		SentDate: time.Date(2026, 12, 30, 14, 17, 52, 0, time.UTC),
		Category: "other",
		BodyText: "Thank you for your payment.\n" +
			"Order Date: December 29, 2026\n" +
			"Confirmation date: 12/29/2026\n" +
			"Issued: 2026-12-29\n" +
			"Copyright 2026 Intermountain Gas Company.",
	})

	if got.EventDate != "" {
		t.Errorf("expected empty EventDate when only booking/copyright dates appear, got %q", got.EventDate)
	}
	if got.DateSource != "email" {
		t.Errorf("DateSource = %q, want email", got.DateSource)
	}
	if got.ConfirmationCode != "" {
		t.Errorf("expected empty ConfirmationCode, got %q", got.ConfirmationCode)
	}
}

func TestExtract_YearlessDateResolution(t *testing.T) {
	// Sent Dec 30, 2026 -> "March 17" is before Dec 23 -> resolves to 2027-03-17
	gotNextYear := extractor.Extract(extractor.Input{
		Subject:  "Trip update for 03/17",
		From:     "planner@example.com",
		SentDate: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		BodyText: "See you soon!",
	})
	if gotNextYear.EventDate != "2027-03-17" || gotNextYear.DateSource != "extracted" {
		t.Errorf("expected 2027-03-17, got %+v", gotNextYear)
	}

	// Sent Oct 4, 2026 -> ride on "Oct 2" is within SentDate - 7 days -> stays 2026-10-02
	gotSameYearRecent := extractor.Extract(extractor.Input{
		Subject:  "Your Uber ride receipt",
		From:     "noreply@uber.com",
		SentDate: time.Date(2026, 10, 4, 10, 0, 0, 0, time.UTC),
		Category: "transport",
		BodyText: "Ride Date: Oct 2\nPickup: Airport\nDropoff: Downtown",
	})
	if gotSameYearRecent.EventDate != "2026-10-02" {
		t.Errorf("expected 2026-10-02, got %q", gotSameYearRecent.EventDate)
	}
}

func TestMergeTravelers_OrderIndependence(t *testing.T) {
	// Shorter names first, fuller names second -> should upgrade in-place without duplicates.
	merged := extractor.MergeTravelers(
		[]string{"Zach Russell", "Meredith Russell"},
		[]string{"Zachary Paul Russell", "Meredith Drew Russell", "Cohen Russell"},
	)
	want := []string{"Zachary Paul Russell", "Meredith Drew Russell", "Cohen Russell"}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("MergeTravelers = %v, want %v", merged, want)
	}
}
