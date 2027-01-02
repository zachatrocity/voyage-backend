package classifier

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectCategory_DomainMatch(t *testing.T) {
	tests := []struct {
		name     string
		subject  string
		from     string
		expected Category
	}{
		{"flight by domain", "Your itinerary", "noreply@delta.com", CategoryFlight},
		{"hotel by domain", "Reservation confirmed", "booking@marriott.com", CategoryHotel},
		{"cruise by domain", "Welcome aboard", "info@carnival.com", CategoryCruise},
		{"car rental by domain", "Your rental", "confirm@hertz.com", CategoryCarRental},
		{"activity by domain", "Your tickets", "tickets@disney.com", CategoryActivity},
		{"activity by disneyonline domain", "Disneyland Confirmation (#20090708)", "Disneyland Reservations <dlr.guest.mail@disneyonline.com>", CategoryActivity},
		{"transport by uber domain", "Your Tuesday evening trip", "noreply@uber.com", CategoryTransport},
		{"transport by lyft domain", "Receipt for your ride", "no-reply@lyft.com", CategoryTransport},
		{"transport by amtrak domain", "eTicket and Receipt", "etickets@amtrak.com", CategoryTransport},
		{"transport by brightline domain", "Your train trip", "hello@brightline.com", CategoryTransport},
		{"flight by subdomain", "Trip update", "southwestairlines@ifly.southwest.com", CategoryFlight},
		{"transport by subdomain", "Trip summary", "receipts@mail.uber.com", CategoryTransport},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			SetConfigPath("")
			got := DetectCategory(tt.subject, tt.from)
			if got != tt.expected {
				t.Errorf("DetectCategory(%q, %q) = %q, want %q", tt.subject, tt.from, got, tt.expected)
			}
		})
	}
}

func TestDetectCategory_SubjectKeyword(t *testing.T) {
	tests := []struct {
		name     string
		subject  string
		from     string
		expected Category
	}{
		{"flight by subject", "Your Flight Confirmation", "noreply@unknown.com", CategoryFlight},
		{"hotel by subject", "Hotel Reservation Details", "noreply@unknown.com", CategoryHotel},
		{"cruise by subject", "Cruise Embarkation Info", "noreply@unknown.com", CategoryCruise},
		{"car rental by subject", "Your Rental Confirmation", "noreply@unknown.com", CategoryCarRental},
		{"activity by subject", "Your Admission Pass", "noreply@unknown.com", CategoryActivity},
		{"transport by rideshare receipt", "Your ride receipt for Tuesday", "receipts@unknown.com", CategoryTransport},
		{"transport by airport transfer", "Airport Transfer Details", "bookings@unknown.com", CategoryTransport},
		{"transport by train ticket", "Your Train Ticket to Boston", "sales@unknown.com", CategoryTransport},
		{"transport by shuttle", "Airport Shuttle Pickup Info", "info@unknown.com", CategoryTransport},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			SetConfigPath("")
			got := DetectCategory(tt.subject, tt.from)
			if got != tt.expected {
				t.Errorf("DetectCategory(%q, %q) = %q, want %q", tt.subject, tt.from, got, tt.expected)
			}
		})
	}
}

func TestDetectCategory_NonFlightConfirmationNotFlight(t *testing.T) {
	SetConfigPath("")
	tests := []struct {
		name     string
		subject  string
		from     string
		expected Category
	}{
		{"utility payment confirmation", "Payment Confirmation", "CustomerService@intgas.com", CategoryOther},
		{"generic order confirmation", "Order Confirmation #12345", "orders@shop.example.com", CategoryOther},
		{"disneyland confirmation", "Disneyland Confirmation (#20090708)", "dlr.guest.mail@disneyonline.com", CategoryActivity},
		{"hotel confirmation", "Hotel Confirmation #999", "info@boutiqueinn.example.com", CategoryHotel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectCategory(tt.subject, tt.from)
			if got != tt.expected {
				t.Errorf("DetectCategory(%q, %q) = %q, want %q", tt.subject, tt.from, got, tt.expected)
			}
		})
	}
}

func TestDetectCategory_FallbackOther(t *testing.T) {
	SetConfigPath("")
	got := DetectCategory("Hello world", "someone@example.com")
	if got != CategoryOther {
		t.Errorf("expected CategoryOther, got %q", got)
	}
}

func TestDetectCategory_DomainPriority(t *testing.T) {
	SetConfigPath("")
	// Domain should win even if subject contains keywords for another category
	got := DetectCategory("Your Hotel Reservation", "noreply@delta.com")
	if got != CategoryFlight {
		t.Errorf("expected domain match (flight), got %q", got)
	}
}

func TestDetectCategory_AngleBracketFrom(t *testing.T) {
	SetConfigPath("")
	got := DetectCategory("Booking confirmed", "Delta Airlines <noreply@delta.com>")
	if got != CategoryFlight {
		t.Errorf("expected flight, got %q", got)
	}
}

func TestDetectCategory_CaseInsensitive(t *testing.T) {
	SetConfigPath("")
	got := DetectCategory("YOUR FLIGHT DEPARTING SOON", "unknown@example.com")
	if got != CategoryFlight {
		t.Errorf("expected flight from uppercase subject, got %q", got)
	}
}

func TestDetectCategory_CustomConfigFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "classifiers.yaml")
	content := `categories:
  flight:
    domains:
      - customair.com
    subject_keywords:
      - custom flight
`
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	SetConfigPath("")
	t.Cleanup(func() { SetConfigPath("") })
	t.Setenv("VOYAGE_CLASSIFIERS_PATH", cfgPath)

	got := DetectCategory("anything", "info@customair.com")
	if got != CategoryFlight {
		t.Errorf("expected flight from custom config, got %q", got)
	}

	// Default domains should NOT match when custom config is loaded
	got = DetectCategory("anything", "info@delta.com")
	if got == CategoryFlight {
		t.Error("delta.com should not match in custom config")
	}
}
