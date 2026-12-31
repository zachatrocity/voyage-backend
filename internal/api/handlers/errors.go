package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

func respondStoreError(c echo.Context, baseMessage string, err error) error {
	return c.JSON(http.StatusInternalServerError, map[string]any{
		"error": baseMessage + ": " + err.Error(),
	})
}
