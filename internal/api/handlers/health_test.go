package handlers_test

import (
	"net/http"
	"testing"

	"github.com/zachatrocity/voyage/internal/api/handlers"
	"github.com/zachatrocity/voyage/internal/store"
	"github.com/zachatrocity/voyage/internal/testutil"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open(:memory:): %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestHealthCheck(t *testing.T) {
	s := openTestStore(t)
	h := handlers.NewEmailHandler(s)

	e := testutil.NewTestEcho()
	e.GET("/health", h.HealthCheck)

	req, rec := testutil.NewRequest(http.MethodGet, "/health", nil)
	e.ServeHTTP(rec, req)

	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.AssertJSONKey(t, rec, "status", "up")
	testutil.AssertJSONKey(t, rec, "database", "ok")
	testutil.AssertJSONKey(t, rec, "version", "0.1.0")
}
