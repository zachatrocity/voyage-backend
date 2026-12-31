package handlers

import (
	"log"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/zachatrocity/voyage/internal/classifier"
	"github.com/zachatrocity/voyage/internal/store"
)

// ClassifierHandler manages classifier config and triggers re-classification in SQLite.
type ClassifierHandler struct {
	store *store.Store
}

// NewClassifierHandler creates a ClassifierHandler with an optional SQLite store for re-classification.
func NewClassifierHandler(s *store.Store) *ClassifierHandler {
	return &ClassifierHandler{store: s}
}

func (h *ClassifierHandler) reclassify(c echo.Context) {
	if h.store == nil {
		return
	}
	updated, err := h.store.ReclassifyAll(c.Request().Context(), func(subject, from string) string {
		return string(classifier.DetectCategory(subject, from))
	})
	if err != nil {
		log.Printf("Warning: failed to reclassify emails after classifier update: %v", err)
		return
	}
	log.Printf("Reclassified %d stored emails", updated)
}

// GetClassifiers godoc
// @Summary Get classifier config
// @Description Returns the current classifier configuration (categories, domains, keywords)
// @Tags classifiers
// @Accept json
// @Produce json
// @Success 200 {object} classifier.ClassifiersConfig
// @Router /classifiers [get]
func (h *ClassifierHandler) GetClassifiers(c echo.Context) error {
	return c.JSON(http.StatusOK, classifier.GetConfig())
}

// UpdateClassifiers godoc
// @Summary Update classifier config
// @Description Replaces the classifier configuration, persists to YAML, and reclassifies stored emails.
// @Tags classifiers
// @Accept json
// @Produce json
// @Param body body classifier.ClassifiersConfig true "Classifier config"
// @Success 200 {object} classifier.ClassifiersConfig
// @Failure 400 {object} map[string]interface{}
// @Failure 500 {object} map[string]string
// @Router /classifiers [put]
func (h *ClassifierHandler) UpdateClassifiers(c echo.Context) error {
	var req classifier.ClassifiersConfig
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]interface{}{
			"error": "invalid request body",
		})
	}

	if err := classifier.ValidateConfig(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]interface{}{
			"error": err.Error(),
		})
	}

	if err := classifier.WriteConfig(req); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": err.Error(),
		})
	}

	h.reclassify(c)
	return c.JSON(http.StatusOK, classifier.GetConfig())
}

// ResetClassifiers godoc
// @Summary Reset classifier config to defaults
// @Description Restores the built-in default classifier configuration, persists to YAML, and reclassifies stored emails.
// @Tags classifiers
// @Accept json
// @Produce json
// @Success 200 {object} classifier.ClassifiersConfig
// @Failure 500 {object} map[string]string
// @Router /classifiers/reset [post]
func (h *ClassifierHandler) ResetClassifiers(c echo.Context) error {
	cfg, err := classifier.WriteDefaultConfig()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": err.Error(),
		})
	}

	h.reclassify(c)
	return c.JSON(http.StatusOK, cfg)
}

// Package-level helpers preserved for direct handler tests without a store.
func GetClassifiers(c echo.Context) error    { return NewClassifierHandler(nil).GetClassifiers(c) }
func UpdateClassifiers(c echo.Context) error { return NewClassifierHandler(nil).UpdateClassifiers(c) }
func ResetClassifiers(c echo.Context) error  { return NewClassifierHandler(nil).ResetClassifiers(c) }
