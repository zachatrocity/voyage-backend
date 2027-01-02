package extractor

import (
	"fmt"
	"sort"
	"strings"
)

var categoryDisplayOrder = []string{
	"flight",
	"hotel",
	"cruise",
	"car_rental",
	"transport",
	"activity",
	"other",
}

// BuildTripSummary aggregates flights, stays, car rentals, cruises, activities,
// ground transports, travelers, dates, and confirmation codes across all emails in a trip.
func BuildTripSummary(items []TripEmailSummaryInput) TripSummary {
	var summary TripSummary
	if len(items) == 0 {
		return summary
	}

	var (
		allFlights      []FlightSegment
		allStays        []HotelDetails
		allCars         []CarRentalDetails
		allCruises      []CruiseDetails
		allActivities   []ActivityDetails
		allTransports   []TransportDetails
		travelerLists   [][]string
		catSet          = make(map[string]struct{})
		seenConfirmCode = make(map[string]int)
		confirmations   []ConfirmationEntry
		minDate         string
		maxDate         string
	)

	recordDate := func(d string) {
		if d == "" {
			return
		}
		if minDate == "" || d < minDate {
			minDate = d
		}
		if maxDate == "" || d > maxDate {
			maxDate = d
		}
	}

	for _, item := range items {
		d := item.Details
		cat := strings.ToLower(strings.TrimSpace(item.Category))
		if d.CategoryHint != "" {
			cat = strings.ToLower(strings.TrimSpace(d.CategoryHint))
		}
		if cat == "" {
			cat = "other"
		}
		catSet[cat] = struct{}{}

		if d.DateSource == "extracted" || d.EventDate != "" {
			recordDate(d.EventDate)
			recordDate(d.EventEndDate)
		}

		if len(d.Travelers) > 0 {
			travelerLists = append(travelerLists, d.Travelers)
		}

		for _, f := range d.Flights {
			allFlights = append(allFlights, f)
			recordDate(f.DepartureDate)
			recordDate(f.ArrivalDate)
		}
		if d.Hotel != nil {
			allStays = append(allStays, *d.Hotel)
			recordDate(d.Hotel.CheckInDate)
			recordDate(d.Hotel.CheckOutDate)
		}
		if d.CarRental != nil {
			allCars = append(allCars, *d.CarRental)
			recordDate(d.CarRental.PickupDate)
			recordDate(d.CarRental.ReturnDate)
		}
		if d.Cruise != nil {
			allCruises = append(allCruises, *d.Cruise)
			recordDate(d.Cruise.DepartureDate)
			recordDate(d.Cruise.ReturnDate)
		}
		if d.Activity != nil {
			allActivities = append(allActivities, *d.Activity)
			recordDate(d.Activity.Date)
			recordDate(d.Activity.EndDate)
		}
		if d.Transport != nil {
			allTransports = append(allTransports, *d.Transport)
			recordDate(d.Transport.Date)
		}

		if code := strings.ToUpper(strings.TrimSpace(d.ConfirmationCode)); code != "" {
			if idx, exists := seenConfirmCode[code]; exists {
				// Enrich existing confirmation entry if it lacked provider/label.
				if confirmations[idx].Provider == "" && d.Provider != "" {
					confirmations[idx].Provider = d.Provider
				}
				if confirmations[idx].Label == "" && d.Title != "" {
					confirmations[idx].Label = d.Title
				}
			} else {
				seenConfirmCode[code] = len(confirmations)
				confirmations = append(confirmations, ConfirmationEntry{
					Code:      code,
					Category:  cat,
					Provider:  d.Provider,
					Label:     d.Title,
					MessageID: item.MessageID,
				})
			}
		}
	}

	// Deduplicate and sort flights chronologically.
	allFlights = deduplicateFlights(allFlights)
	sort.SliceStable(allFlights, func(i, j int) bool {
		if allFlights[i].DepartureDate != allFlights[j].DepartureDate {
			if allFlights[i].DepartureDate == "" {
				return false
			}
			if allFlights[j].DepartureDate == "" {
				return true
			}
			return allFlights[i].DepartureDate < allFlights[j].DepartureDate
		}
		mi := TimeToMinutes(allFlights[i].DepartureTime)
		mj := TimeToMinutes(allFlights[j].DepartureTime)
		if mi != mj {
			if mi < 0 {
				return false
			}
			if mj < 0 {
				return true
			}
			return mi < mj
		}
		return allFlights[i].FlightNumber < allFlights[j].FlightNumber
	})

	// Sort other collections chronologically.
	sort.SliceStable(allStays, func(i, j int) bool {
		return compareDatesAsc(allStays[i].CheckInDate, allStays[j].CheckInDate)
	})
	sort.SliceStable(allCars, func(i, j int) bool {
		return compareDatesAsc(allCars[i].PickupDate, allCars[j].PickupDate)
	})
	sort.SliceStable(allCruises, func(i, j int) bool {
		return compareDatesAsc(allCruises[i].DepartureDate, allCruises[j].DepartureDate)
	})
	sort.SliceStable(allActivities, func(i, j int) bool {
		return compareDatesAsc(allActivities[i].Date, allActivities[j].Date)
	})
	sort.SliceStable(allTransports, func(i, j int) bool {
		return compareDatesAsc(allTransports[i].Date, allTransports[j].Date)
	})

	summary.Flights = allFlights
	summary.Stays = allStays
	summary.CarRentals = allCars
	summary.Cruises = allCruises
	summary.Activities = allActivities
	summary.Transports = allTransports
	summary.Confirmations = confirmations

	// Merge travelers across all emails in the trip.
	mergedTravelers := MergeTravelers(travelerLists...)
	summary.Travelers = mergedTravelers
	summary.TravelerCount = len(mergedTravelers)

	// Date span & nights.
	summary.StartDate = minDate
	if maxDate != "" && maxDate != minDate {
		summary.EndDate = maxDate
		summary.Nights = daysBetween(minDate, maxDate)
	}

	// Route & airline summary derived from chronologically ordered flights.
	if len(allFlights) > 0 {
		first := allFlights[0]
		last := allFlights[len(allFlights)-1]
		summary.OriginCode = first.DepartureAirport
		summary.OriginCity = first.DepartureCity

		isRoundTrip := len(allFlights) >= 2 &&
			first.DepartureAirport != "" &&
			last.ArrivalAirport == first.DepartureAirport

		if isRoundTrip {
			// Pick the turnaround destination (first leg arrival, or midpoint leg).
			destLeg := first
			for _, f := range allFlights {
				if f.ArrivalAirport != "" && f.ArrivalAirport != first.DepartureAirport {
					destLeg = f
					break
				}
			}
			summary.DestCode = destLeg.ArrivalAirport
			summary.DestCity = destLeg.ArrivalCity
			if summary.OriginCode != "" && summary.DestCode != "" {
				summary.Route = fmt.Sprintf("%s ⇄ %s", summary.OriginCode, summary.DestCode)
			}
		} else {
			summary.DestCode = last.ArrivalAirport
			summary.DestCity = last.ArrivalCity
			if summary.OriginCode != "" && summary.DestCode != "" {
				summary.Route = fmt.Sprintf("%s → %s", summary.OriginCode, summary.DestCode)
			}
		}

		seenAirlines := make(map[string]struct{})
		var airlines []string
		for _, f := range allFlights {
			if f.Airline == "" {
				continue
			}
			key := strings.ToLower(f.Airline)
			if _, ok := seenAirlines[key]; ok {
				continue
			}
			seenAirlines[key] = struct{}{}
			airlines = append(airlines, f.Airline)
		}
		summary.AirlineSummary = strings.Join(airlines, ", ")
	}

	// Categories in display order.
	var categories []string
	used := make(map[string]struct{})
	for _, cat := range categoryDisplayOrder {
		if _, ok := catSet[cat]; ok {
			categories = append(categories, cat)
			used[cat] = struct{}{}
		}
	}
	var customCats []string
	for cat := range catSet {
		if _, ok := used[cat]; !ok {
			customCats = append(customCats, cat)
		}
	}
	sort.Strings(customCats)
	categories = append(categories, customCats...)
	summary.Categories = categories

	return summary
}

func compareDatesAsc(a, b string) bool {
	if a == b {
		return false
	}
	if a == "" {
		return false
	}
	if b == "" {
		return true
	}
	return a < b
}
