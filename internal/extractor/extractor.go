package extractor

import (
	"fmt"
	"strings"
)

// Extract parses structured travel details from an email's headers and bodies.
func Extract(in Input) TravelDetails {
	doc := normalizeDoc(in)
	cat := strings.ToLower(strings.TrimSpace(in.Category))

	details := TravelDetails{
		ConfirmationCode: extractConfirmationCode(doc),
		Travelers:        extractTravelers(doc),
	}

	flights := extractFlights(doc, in.SentDate, cat)
	hotel, strongHotel := extractHotel(doc, in.SentDate, cat)
	cruise, strongCruise := extractCruise(doc, in.SentDate, cat)
	carRental, strongCar := extractCarRental(doc, in.SentDate, cat)
	transport, strongTransport := extractTransport(doc, in.SentDate, cat)
	activity, strongActivity := extractActivity(doc, in.SentDate, cat)

	// Select primary domain struct and refined category hint.
	primary := ""
	switch {
	case len(flights) > 0:
		primary = "flight"
		details.CategoryHint = "flight"
		details.Flights = flights
	case hotel != nil && strongHotel:
		primary = "hotel"
		details.CategoryHint = "hotel"
		details.Hotel = hotel
	case cruise != nil && strongCruise:
		primary = "cruise"
		details.CategoryHint = "cruise"
		details.Cruise = cruise
	case carRental != nil && strongCar:
		primary = "car_rental"
		details.CategoryHint = "car_rental"
		details.CarRental = carRental
	case transport != nil && strongTransport:
		primary = "transport"
		details.CategoryHint = "transport"
		details.Transport = transport
	case activity != nil && strongActivity:
		primary = "activity"
		details.CategoryHint = "activity"
		details.Activity = activity
	default:
		// Fall back to weak match matching the input category.
		switch cat {
		case "hotel":
			if hotel != nil {
				primary = "hotel"
				details.Hotel = hotel
			}
		case "cruise":
			if cruise != nil {
				primary = "cruise"
				details.Cruise = cruise
			}
		case "car_rental":
			if carRental != nil {
				primary = "car_rental"
				details.CarRental = carRental
			}
		case "transport":
			if transport != nil {
				primary = "transport"
				details.Transport = transport
			}
		case "activity":
			if activity != nil {
				primary = "activity"
				details.Activity = activity
			}
		}
	}

	switch primary {
	case "flight":
		applyFlightDetails(&details)
	case "hotel":
		applyHotelDetails(&details, doc)
	case "cruise":
		applyCruiseDetails(&details, doc)
	case "car_rental":
		applyCarRentalDetails(&details, doc)
	case "transport":
		applyTransportDetails(&details, doc)
	case "activity":
		applyActivityDetails(&details, doc)
	}

	// Fallback travel date extraction when structured fields did not yield a date.
	if details.EventDate == "" {
		if s1, s2 := findFallbackTravelDate(doc, in.SentDate); s1 != "" {
			details.EventDate = s1
			if details.EventEndDate == "" && s2 != "" && s2 != s1 {
				details.EventEndDate = s2
			}
		}
	}

	if details.EventEndDate == details.EventDate {
		details.EventEndDate = ""
	}

	if details.EventDate != "" {
		details.DateSource = "extracted"
	} else {
		details.DateSource = "email"
	}

	return details
}

func applyFlightDetails(d *TravelDetails) {
	if len(d.Flights) == 0 {
		return
	}
	first := d.Flights[0]
	last := d.Flights[len(d.Flights)-1]

	earliest := ""
	latest := ""
	for _, f := range d.Flights {
		if f.DepartureDate != "" {
			if earliest == "" || f.DepartureDate < earliest {
				earliest = f.DepartureDate
			}
			if latest == "" || f.DepartureDate > latest {
				latest = f.DepartureDate
			}
		}
		if f.ArrivalDate != "" {
			if latest == "" || f.ArrivalDate > latest {
				latest = f.ArrivalDate
			}
		}
	}

	d.EventDate = earliest
	if latest != "" && latest != earliest {
		d.EventEndDate = latest
	}
	d.EventTime = first.DepartureTime
	d.Provider = first.Airline

	isRoundTrip := len(d.Flights) >= 2 &&
		first.DepartureAirport != "" &&
		last.ArrivalAirport == first.DepartureAirport

	if first.DepartureAirport != "" {
		if isRoundTrip && first.ArrivalAirport != "" {
			d.Title = fmt.Sprintf("%s ⇄ %s", first.DepartureAirport, first.ArrivalAirport)
			if first.ArrivalCity != "" {
				d.Location = first.ArrivalCity
			} else {
				d.Location = first.ArrivalAirport
			}
		} else if last.ArrivalAirport != "" {
			d.Title = fmt.Sprintf("%s → %s", first.DepartureAirport, last.ArrivalAirport)
			if last.ArrivalCity != "" {
				d.Location = last.ArrivalCity
			} else {
				d.Location = last.ArrivalAirport
			}
		}
	}

	var subParts []string
	if d.Provider != "" {
		subParts = append(subParts, d.Provider)
	}
	var flightNums []string
	for _, f := range d.Flights {
		if f.FlightNumber != "" {
			flightNums = append(flightNums, f.FlightNumber)
		}
	}
	if len(flightNums) > 0 {
		subParts = append(subParts, strings.Join(flightNums, " / "))
	}
	if isRoundTrip && first.DepartureCity != "" && first.ArrivalCity != "" {
		subParts = append(subParts, fmt.Sprintf("%s to %s", first.DepartureCity, first.ArrivalCity))
	} else if first.DepartureTime != "" && first.ArrivalTime != "" && len(d.Flights) == 1 {
		subParts = append(subParts, fmt.Sprintf("%s – %s", first.DepartureTime, first.ArrivalTime))
	}
	d.Subtitle = strings.Join(subParts, " · ")
}

func applyHotelDetails(d *TravelDetails, doc normalizedDoc) {
	h := d.Hotel
	if h == nil {
		return
	}
	d.EventDate = h.CheckInDate
	d.EventEndDate = h.CheckOutDate
	d.EventTime = h.CheckInTime

	if h.PropertyName != "" {
		d.Provider = h.PropertyName
		d.Title = h.PropertyName
	} else if doc.fromName != "" {
		d.Provider = doc.fromName
		d.Title = doc.fromName
	}

	if h.Address != "" {
		d.Location = h.Address
	} else if h.PropertyName != "" {
		d.Location = h.PropertyName
	}

	var subParts []string
	if h.Nights == 1 {
		subParts = append(subParts, "1 night")
	} else if h.Nights > 1 {
		subParts = append(subParts, fmt.Sprintf("%d nights", h.Nights))
	}
	if h.RoomType != "" {
		subParts = append(subParts, h.RoomType)
	}
	d.Subtitle = strings.Join(subParts, " · ")
}

func applyCruiseDetails(d *TravelDetails, doc normalizedDoc) {
	cr := d.Cruise
	if cr == nil {
		return
	}
	d.EventDate = cr.DepartureDate
	d.EventEndDate = cr.ReturnDate
	d.Provider = cr.CruiseLine
	if d.Provider == "" {
		d.Provider = doc.fromName
	}
	if cr.ShipName != "" {
		d.Title = cr.ShipName
	} else if cr.CruiseLine != "" {
		d.Title = cr.CruiseLine + " Cruise"
	}
	d.Location = cr.EmbarkationPort

	var subParts []string
	if cr.CruiseLine != "" && cr.CruiseLine != d.Title {
		subParts = append(subParts, cr.CruiseLine)
	}
	if cr.EmbarkationPort != "" {
		subParts = append(subParts, cr.EmbarkationPort)
	}
	if cr.Stateroom != "" {
		subParts = append(subParts, cr.Stateroom)
	}
	d.Subtitle = strings.Join(subParts, " · ")
}

func applyCarRentalDetails(d *TravelDetails, doc normalizedDoc) {
	c := d.CarRental
	if c == nil {
		return
	}
	d.EventDate = c.PickupDate
	d.EventEndDate = c.ReturnDate
	d.EventTime = c.PickupTime
	d.Provider = c.Company
	if d.Provider == "" {
		d.Provider = doc.fromName
	}
	if c.Company != "" {
		d.Title = c.Company + " Car Rental"
	} else {
		d.Title = "Car Rental"
	}
	d.Location = c.PickupLocation

	var subParts []string
	if c.VehicleClass != "" {
		subParts = append(subParts, c.VehicleClass)
	}
	if c.PickupLocation != "" {
		subParts = append(subParts, c.PickupLocation)
	}
	d.Subtitle = strings.Join(subParts, " · ")
}

func applyTransportDetails(d *TravelDetails, doc normalizedDoc) {
	tr := d.Transport
	if tr == nil {
		return
	}
	d.EventDate = tr.Date
	d.EventTime = tr.Time
	d.Provider = tr.Provider
	if d.Provider == "" {
		d.Provider = doc.fromName
	}

	if tr.PickupLocation != "" && tr.DropoffLocation != "" {
		d.Title = fmt.Sprintf("%s → %s", tr.PickupLocation, tr.DropoffLocation)
	} else if tr.Provider != "" && tr.Mode != "" {
		d.Title = fmt.Sprintf("%s %s", tr.Provider, strings.ToUpper(tr.Mode[:1])+tr.Mode[1:])
	} else if tr.Provider != "" {
		d.Title = tr.Provider
	}

	if tr.DropoffLocation != "" {
		d.Location = tr.DropoffLocation
	} else {
		d.Location = tr.PickupLocation
	}

	var subParts []string
	if tr.Provider != "" {
		subParts = append(subParts, tr.Provider)
	}
	if tr.Mode != "" {
		subParts = append(subParts, strings.ToUpper(tr.Mode[:1])+tr.Mode[1:])
	}
	d.Subtitle = strings.Join(subParts, " · ")
}

func applyActivityDetails(d *TravelDetails, doc normalizedDoc) {
	a := d.Activity
	if a == nil {
		return
	}
	d.EventDate = a.Date
	d.EventEndDate = a.EndDate
	d.EventTime = a.Time
	d.Provider = a.Venue
	if d.Provider == "" {
		d.Provider = doc.fromName
	}
	d.Title = a.Name
	d.Location = a.Venue

	var subParts []string
	if a.TicketType != "" && !strings.EqualFold(a.TicketType, a.Name) {
		subParts = append(subParts, a.TicketType)
	}
	if a.Quantity > 0 {
		if a.Quantity == 1 {
			subParts = append(subParts, "1 ticket")
		} else {
			subParts = append(subParts, fmt.Sprintf("%d tickets", a.Quantity))
		}
	}
	d.Subtitle = strings.Join(subParts, " · ")
}
