package extractor

import "time"

// Input holds the email fields inspected by Extract.
type Input struct {
	Subject  string
	From     string
	SentDate time.Time
	BodyText string
	BodyHTML string
	Category string
}

// TravelDetails represents structured travel metadata extracted from an email.
type TravelDetails struct {
	EventDate        string            `json:"event_date,omitempty"`
	EventEndDate     string            `json:"event_end_date,omitempty"`
	EventTime        string            `json:"event_time,omitempty"`
	DateSource       string            `json:"date_source,omitempty"`
	CategoryHint     string            `json:"category_hint,omitempty"`
	ConfirmationCode string            `json:"confirmation_code,omitempty"`
	Title            string            `json:"title,omitempty"`
	Subtitle         string            `json:"subtitle,omitempty"`
	Provider         string            `json:"provider,omitempty"`
	Location         string            `json:"location,omitempty"`
	Travelers        []string          `json:"travelers,omitempty"`
	Flights          []FlightSegment   `json:"flights,omitempty"`
	Hotel            *HotelDetails     `json:"hotel,omitempty"`
	CarRental        *CarRentalDetails `json:"car_rental,omitempty"`
	Cruise           *CruiseDetails    `json:"cruise,omitempty"`
	Activity         *ActivityDetails  `json:"activity,omitempty"`
	Transport        *TransportDetails `json:"transport,omitempty"`
}

// FlightSegment represents one flight leg extracted from an itinerary email.
type FlightSegment struct {
	FlightNumber     string `json:"flight_number,omitempty"`
	Airline          string `json:"airline,omitempty"`
	DepartureAirport string `json:"departure_airport,omitempty"`
	DepartureCity    string `json:"departure_city,omitempty"`
	ArrivalAirport   string `json:"arrival_airport,omitempty"`
	ArrivalCity      string `json:"arrival_city,omitempty"`
	DepartureDate    string `json:"departure_date,omitempty"`
	DepartureTime    string `json:"departure_time,omitempty"`
	ArrivalDate      string `json:"arrival_date,omitempty"`
	ArrivalTime      string `json:"arrival_time,omitempty"`
	Duration         string `json:"duration,omitempty"`
	Seat             string `json:"seat,omitempty"`
}

// HotelDetails represents structured lodging details extracted from an email.
type HotelDetails struct {
	PropertyName string `json:"property_name,omitempty"`
	CheckInDate  string `json:"check_in_date,omitempty"`
	CheckInTime  string `json:"check_in_time,omitempty"`
	CheckOutDate string `json:"check_out_date,omitempty"`
	CheckOutTime string `json:"check_out_time,omitempty"`
	Nights       int    `json:"nights,omitempty"`
	RoomType     string `json:"room_type,omitempty"`
	Address      string `json:"address,omitempty"`
}

// CarRentalDetails represents structured car rental details extracted from an email.
type CarRentalDetails struct {
	Company        string `json:"company,omitempty"`
	PickupLocation string `json:"pickup_location,omitempty"`
	PickupDate     string `json:"pickup_date,omitempty"`
	PickupTime     string `json:"pickup_time,omitempty"`
	ReturnDate     string `json:"return_date,omitempty"`
	ReturnTime     string `json:"return_time,omitempty"`
	VehicleClass   string `json:"vehicle_class,omitempty"`
}

// CruiseDetails represents structured cruise details extracted from an email.
type CruiseDetails struct {
	CruiseLine      string `json:"cruise_line,omitempty"`
	ShipName        string `json:"ship_name,omitempty"`
	EmbarkationPort string `json:"embarkation_port,omitempty"`
	DepartureDate   string `json:"departure_date,omitempty"`
	ReturnDate      string `json:"return_date,omitempty"`
	Stateroom       string `json:"stateroom,omitempty"`
}

// ActivityDetails represents structured activity, park, or ticket details extracted from an email.
type ActivityDetails struct {
	Name       string `json:"name,omitempty"`
	Venue      string `json:"venue,omitempty"`
	Date       string `json:"date,omitempty"`
	EndDate    string `json:"end_date,omitempty"`
	Time       string `json:"time,omitempty"`
	TicketType string `json:"ticket_type,omitempty"`
	Quantity   int    `json:"quantity,omitempty"`
}

// TransportDetails represents structured rideshare, train, or shuttle details extracted from an email.
type TransportDetails struct {
	Provider        string `json:"provider,omitempty"`
	PickupLocation  string `json:"pickup_location,omitempty"`
	DropoffLocation string `json:"dropoff_location,omitempty"`
	Date            string `json:"date,omitempty"`
	Time            string `json:"time,omitempty"`
	Mode            string `json:"mode,omitempty"`
}

// ConfirmationEntry represents a deduplicated confirmation/reservation code within a trip summary.
type ConfirmationEntry struct {
	Code      string `json:"code"`
	Category  string `json:"category,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Label     string `json:"label,omitempty"`
	MessageID string `json:"message_id,omitempty"`
}

// TripEmailSummaryInput provides one email's extracted details for trip-level aggregation.
type TripEmailSummaryInput struct {
	MessageID string
	Category  string
	Details   TravelDetails
}

// TripSummary aggregates structured travel data across all emails associated with a trip.
type TripSummary struct {
	Route          string              `json:"route,omitempty"`
	OriginCode     string              `json:"origin_code,omitempty"`
	OriginCity     string              `json:"origin_city,omitempty"`
	DestCode       string              `json:"dest_code,omitempty"`
	DestCity       string              `json:"dest_city,omitempty"`
	AirlineSummary string              `json:"airline_summary,omitempty"`
	StartDate      string              `json:"start_date,omitempty"`
	EndDate        string              `json:"end_date,omitempty"`
	Nights         int                 `json:"nights,omitempty"`
	Travelers      []string            `json:"travelers,omitempty"`
	TravelerCount  int                 `json:"traveler_count,omitempty"`
	Categories     []string            `json:"categories,omitempty"`
	Flights        []FlightSegment     `json:"flights,omitempty"`
	Stays          []HotelDetails      `json:"stays,omitempty"`
	CarRentals     []CarRentalDetails  `json:"car_rentals,omitempty"`
	Cruises        []CruiseDetails     `json:"cruises,omitempty"`
	Activities     []ActivityDetails   `json:"activities,omitempty"`
	Transports     []TransportDetails  `json:"transports,omitempty"`
	Confirmations  []ConfirmationEntry `json:"confirmations,omitempty"`
}
