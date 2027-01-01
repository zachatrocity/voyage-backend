package handlers

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/zachatrocity/voyage/internal/store"
)

// EmailHandler holds health and email HTTP handlers backed by SQLite.
type EmailHandler struct {
	store *store.Store
}

// NewEmailHandler creates an EmailHandler backed by the given store.
func NewEmailHandler(s *store.Store) *EmailHandler {
	return &EmailHandler{store: s}
}

// HealthCheck godoc
// @Summary Health check endpoint
// @Description Get the health status of the API and SQLite database connection
// @Tags health
// @Accept json
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Router /health [get]
func (h *EmailHandler) HealthCheck(c echo.Context) error {
	dbStatus := "ok"
	if h.store == nil {
		dbStatus = "error: store not initialized"
	} else if err := h.store.Ping(c.Request().Context()); err != nil {
		dbStatus = "error: " + err.Error()
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":    "up",
		"database":  dbStatus,
		"version":   "0.1.0",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

// Search godoc
// @Summary Search emails
// @Description Search for emails using full-text and structured filters (tag:, from:, subject:, category:, OR, *)
// @Tags search
// @Accept json
// @Produce json
// @Param q query string true "Search query"
// @Param limit query string false "Result limit" default(50)
// @Param sort query string false "Sort order (oldest_first, newest_first)" default(newest_first)
// @Success 200 {object} store.SearchResults
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /search [get]
func (h *EmailHandler) Search(c echo.Context) error {
	query := c.QueryParam("q")
	if query == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Query parameter 'q' is required",
		})
	}

	limit := 50
	if rawLimit := c.QueryParam("limit"); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	sortParam := c.QueryParam("sort")
	var sortType store.SortType
	switch sortParam {
	case "oldest_first":
		sortType = store.SortOldestFirst
	default:
		sortType = store.SortNewestFirst
	}

	log.Printf("Search request with query: %s, limit: %d, sort: %s", query, limit, sortParam)

	results, err := h.store.SearchEmails(c.Request().Context(), query, limit, sortType)
	if err != nil {
		return respondStoreError(c, "Failed to search emails", err)
	}

	return c.JSON(http.StatusOK, results)
}

// ListTravelEmails godoc
// @Summary List travel emails
// @Description Retrieve emails classified into a travel category (non-other), newest first
// @Tags email
// @Accept json
// @Produce json
// @Param limit query string false "Result limit" default(50)
// @Success 200 {object} store.SearchResults
// @Failure 500 {object} map[string]string
// @Router /emails/travel [get]
func (h *EmailHandler) ListTravelEmails(c echo.Context) error {
	limit := 50
	if rawLimit := c.QueryParam("limit"); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	results, err := h.store.ListTravelEmails(c.Request().Context(), limit)
	if err != nil {
		return respondStoreError(c, "Failed to list travel emails", err)
	}

	return c.JSON(http.StatusOK, results)
}

// GetEmail godoc
// @Summary Get email by ID
// @Description Retrieve a single email by its message ID
// @Tags email
// @Accept json
// @Produce json
// @Param id path string true "Message ID"
// @Success 200 {object} store.EmailResult
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /email/{id} [get]
func (h *EmailHandler) GetEmail(c echo.Context) error {
	messageID := decodeMessageIDParam(c.Param("id"))
	if messageID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID is required",
		})
	}
	if !isLikelyMessageID(messageID) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID format is invalid",
		})
	}

	email, err := h.store.GetEmail(c.Request().Context(), messageID)
	if err != nil {
		return respondStoreError(c, "Failed to retrieve email", err)
	}
	if email == nil {
		return c.JSON(http.StatusNotFound, map[string]string{
			"error": "Email not found",
		})
	}

	return c.JSON(http.StatusOK, email)
}

// GetEmailContent godoc
// @Summary Get full email content by ID
// @Description Retrieve full normalized email body and sanitized HTML by message ID
// @Tags email
// @Accept json
// @Produce json
// @Param id path string true "Message ID"
// @Success 200 {object} store.EmailContentResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /email/{id}/content [get]
func (h *EmailHandler) GetEmailContent(c echo.Context) error {
	messageID := decodeMessageIDParam(c.Param("id"))
	if messageID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID is required",
		})
	}
	if !isLikelyMessageID(messageID) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID format is invalid",
		})
	}

	content, err := h.store.GetEmailContent(c.Request().Context(), messageID)
	if err != nil {
		return respondStoreError(c, "Failed to retrieve email content", err)
	}
	if content == nil {
		return c.JSON(http.StatusNotFound, map[string]string{
			"error": "Email not found",
		})
	}

	return c.JSON(http.StatusOK, content)
}

// TagEmail godoc
// @Summary Tag an email
// @Description Add a tag to an email by its message ID
// @Tags email
// @Accept json
// @Produce json
// @Param id path string true "Message ID"
// @Param tag path string true "Tag to add"
// @Success 200 {object} store.EmailResult
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /email/{id}/tags/{tag} [post]
func (h *EmailHandler) TagEmail(c echo.Context) error {
	messageID := decodeMessageIDParam(c.Param("id"))
	if messageID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID is required",
		})
	}
	if !isLikelyMessageID(messageID) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Message ID format is invalid",
		})
	}

	tag := strings.TrimSpace(decodePathParam(c.Param("tag")))
	if tag == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "tag is required",
		})
	}

	taggedEmail, err := h.store.TagEmail(c.Request().Context(), messageID, tag)
	if err != nil {
		return respondStoreError(c, "Failed to tag email", err)
	}
	if taggedEmail == nil {
		return c.JSON(http.StatusNotFound, map[string]string{
			"error": "Email not found",
		})
	}

	return c.JSON(http.StatusOK, taggedEmail)
}
