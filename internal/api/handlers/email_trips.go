package handlers

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/zachatrocity/voyage/internal/classifier"
	"github.com/zachatrocity/voyage/internal/extractor"
	"github.com/zachatrocity/voyage/internal/store"
)

// associateTripEmailResponse is the JSON shape returned when associating an email with a trip.
type associateTripEmailResponse struct {
	MessageID string   `json:"message_id" example:"<abc123@gmail.com>"`
	TripID    string   `json:"trip_id" example:"2026-cruise"`
	Tags      []string `json:"tags" example:"inbox,trip:2026-cruise,travel"`
}

// TripEmailItem represents an email associated with a trip along with extracted travel metadata.
// @Description An email associated with a trip
type TripEmailItem struct {
	MessageID        string                   `json:"message_id"`
	ThreadID         string                   `json:"thread_id"`
	Date             string                   `json:"date"`
	From             string                   `json:"from"`
	Subject          string                   `json:"subject"`
	Tags             []string                 `json:"tags"`
	Filename         string                   `json:"filename"`
	Category         string                   `json:"category,omitempty"`
	BodyPreview      string                   `json:"body_preview,omitempty"`
	EventDate        string                   `json:"event_date,omitempty"`
	EventEndDate     string                   `json:"event_end_date,omitempty"`
	EventTime        string                   `json:"event_time,omitempty"`
	DateSource       string                   `json:"date_source,omitempty"`
	ConfirmationCode string                   `json:"confirmation_code,omitempty"`
	TravelDetails    *extractor.TravelDetails `json:"travel_details,omitempty"`
}

// tripEmailsResponse is the JSON shape returned when listing emails for a trip.
type tripEmailsResponse struct {
	TripID  string                 `json:"trip_id" example:"2026-cruise"`
	Summary *extractor.TripSummary `json:"summary,omitempty"`
	Emails  []TripEmailItem        `json:"emails"`
}

func extractTripEmail(e store.EmailFull) (string, extractor.TravelDetails) {
	effectiveCat := strings.ToLower(strings.TrimSpace(e.Category))
	detected := strings.ToLower(string(classifier.DetectCategory(e.Subject, e.From)))
	if detected != "" && detected != string(classifier.CategoryOther) {
		effectiveCat = detected
	}
	if effectiveCat == "" {
		effectiveCat = string(classifier.CategoryOther)
	}

	details := extractor.Extract(extractor.Input{
		Subject:  e.Subject,
		From:     e.From,
		SentDate: e.Date,
		BodyText: e.BodyText,
		BodyHTML: e.BodyHTML,
		Category: effectiveCat,
	})
	if details.CategoryHint != "" {
		effectiveCat = details.CategoryHint
	}

	return effectiveCat, details
}

// AssociateTripEmail godoc
// @Summary Associate an email with a trip
// @Description Replace any existing trip association on the email and link it to tripId
// @Tags email,trips
// @Accept json
// @Produce json
// @Param id path string true "Email message ID"
// @Param tripId path string true "Trip ID"
// @Success 200 {object} associateTripEmailResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /email/{id}/trip/{tripId} [post]
func (h *TripHandler) AssociateTripEmail(c echo.Context) error {
	messageID := decodeMessageIDParam(c.Param("id"))
	tripID := strings.TrimSpace(decodePathParam(c.Param("tripId")))

	if !isLikelyMessageID(messageID) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID format is invalid",
		})
	}

	ctx := c.Request().Context()
	if _, err := h.store.GetTrip(ctx, tripID); err != nil {
		if strings.Contains(err.Error(), "not found") {
			return c.JSON(http.StatusNotFound, map[string]string{
				"error": "trip not found",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to look up trip: " + err.Error(),
		})
	}

	result, err := h.store.AssociateEmailTrip(ctx, messageID, tripID)
	if err != nil {
		return respondStoreError(c, "Failed to associate email with trip", err)
	}
	if result == nil {
		return c.JSON(http.StatusNotFound, map[string]string{
			"error": "email not found",
		})
	}

	return c.JSON(http.StatusOK, associateTripEmailResponse{
		MessageID: result.MessageID,
		TripID:    tripID,
		Tags:      result.Tags,
	})
}

// ListTripEmails godoc
// @Summary List emails for a trip
// @Description Get all emails associated with a specific trip, enriched with extracted travel metadata and sorted chronologically by event date
// @Tags email,trips
// @Accept json
// @Produce json
// @Param id path string true "Trip ID"
// @Success 200 {object} tripEmailsResponse
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /trips/{id}/emails [get]
func (h *TripHandler) ListTripEmails(c echo.Context) error {
	tripID := strings.TrimSpace(decodePathParam(c.Param("id")))
	ctx := c.Request().Context()

	if _, err := h.store.GetTrip(ctx, tripID); err != nil {
		if strings.Contains(err.Error(), "not found") {
			return c.JSON(http.StatusNotFound, map[string]string{
				"error": "trip not found",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to look up trip: " + err.Error(),
		})
	}

	results, err := h.store.ListTripEmailsFull(ctx, tripID)
	if err != nil {
		return respondStoreError(c, "Failed to list trip emails", err)
	}

	type sortableTripEmail struct {
		item          TripEmailItem
		effectiveDate string
		eventMinutes  int
		sentDate      time.Time
	}

	sortable := make([]sortableTripEmail, 0, len(results))
	summaryInputs := make([]extractor.TripEmailSummaryInput, 0, len(results))

	for _, e := range results {
		cat, details := extractTripEmail(e)
		detailsCopy := details

		effectiveDate := details.EventDate
		if effectiveDate == "" && !e.Date.IsZero() {
			effectiveDate = e.Date.UTC().Format("2006-01-02")
		}

		item := TripEmailItem{
			MessageID:        e.MessageID,
			ThreadID:         e.ThreadID,
			Date:             e.Date.UTC().Format("2006-01-02T15:04:05Z07:00"),
			From:             e.From,
			Subject:          e.Subject,
			Tags:             e.Tags,
			Filename:         e.Filename,
			Category:         cat,
			BodyPreview:      e.BodyPreview,
			EventDate:        details.EventDate,
			EventEndDate:     details.EventEndDate,
			EventTime:        details.EventTime,
			DateSource:       details.DateSource,
			ConfirmationCode: details.ConfirmationCode,
			TravelDetails:    &detailsCopy,
		}

		sortable = append(sortable, sortableTripEmail{
			item:          item,
			effectiveDate: effectiveDate,
			eventMinutes:  extractor.TimeToMinutes(details.EventTime),
			sentDate:      e.Date,
		})

		summaryInputs = append(summaryInputs, extractor.TripEmailSummaryInput{
			MessageID: e.MessageID,
			Category:  cat,
			Details:   details,
		})
	}

	sort.SliceStable(sortable, func(i, j int) bool {
		a, b := sortable[i], sortable[j]
		if a.effectiveDate != b.effectiveDate {
			if a.effectiveDate == "" {
				return false
			}
			if b.effectiveDate == "" {
				return true
			}
			return a.effectiveDate < b.effectiveDate
		}
		if a.eventMinutes != b.eventMinutes {
			if a.eventMinutes < 0 {
				return false
			}
			if b.eventMinutes < 0 {
				return true
			}
			return a.eventMinutes < b.eventMinutes
		}
		if !a.sentDate.Equal(b.sentDate) {
			return a.sentDate.Before(b.sentDate)
		}
		return a.item.MessageID < b.item.MessageID
	})

	items := make([]TripEmailItem, len(sortable))
	for i, s := range sortable {
		items[i] = s.item
	}

	var summary *extractor.TripSummary
	if len(summaryInputs) > 0 {
		s := extractor.BuildTripSummary(summaryInputs)
		summary = &s
	}

	return c.JSON(http.StatusOK, tripEmailsResponse{
		TripID:  tripID,
		Summary: summary,
		Emails:  items,
	})
}
