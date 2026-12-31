package handlers

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/zachatrocity/voyage/internal/imap"
	"github.com/zachatrocity/voyage/internal/store"
)

// SyncHandler exposes on-demand IMAP sync trigger and live status endpoints.
type SyncHandler struct {
	syncer *imap.Syncer
	store  *store.Store
}

// NewSyncHandler creates a SyncHandler.
func NewSyncHandler(syncer *imap.Syncer, s *store.Store) *SyncHandler {
	return &SyncHandler{syncer: syncer, store: s}
}

type syncStatusResponse struct {
	Running         bool                 `json:"running"`
	Enabled         bool                 `json:"enabled"`
	LastStartedAt   string               `json:"last_started_at,omitempty"`
	LastCompletedAt string               `json:"last_completed_at,omitempty"`
	LastError       string               `json:"last_error,omitempty"`
	Accounts        []imap.AccountStatus `json:"accounts"`
	TotalEmails     int                  `json:"total_emails"`
	Folders         []store.SyncState    `json:"folders"`
}

type triggerSyncResponse struct {
	Started bool            `json:"started"`
	Message string          `json:"message"`
	Status  imap.SyncStatus `json:"status"`
}

// TriggerSync godoc
// @Summary Trigger mail sync
// @Description Triggers an asynchronous IMAP sync across configured accounts
// @Tags sync
// @Produce json
// @Success 202 {object} triggerSyncResponse
// @Success 200 {object} triggerSyncResponse
// @Router /sync [post]
func (h *SyncHandler) TriggerSync(c echo.Context) error {
	if h.syncer == nil {
		return c.JSON(http.StatusOK, triggerSyncResponse{
			Started: false,
			Message: "IMAP sync is not configured",
			Status:  imap.SyncStatus{Enabled: false, Accounts: []imap.AccountStatus{}},
		})
	}

	status := h.syncer.Status()
	if !status.Enabled {
		return c.JSON(http.StatusOK, triggerSyncResponse{
			Started: false,
			Message: "No IMAP accounts configured",
			Status:  status,
		})
	}

	started := h.syncer.TriggerSync(context.Background())
	if !started {
		return c.JSON(http.StatusOK, triggerSyncResponse{
			Started: false,
			Message: "Sync already in progress",
			Status:  h.syncer.Status(),
		})
	}

	return c.JSON(http.StatusAccepted, triggerSyncResponse{
		Started: true,
		Message: "Sync started",
		Status:  h.syncer.Status(),
	})
}

// GetSyncStatus godoc
// @Summary Get mail sync status
// @Description Returns live IMAP sync worker status, per-folder cursors, and stored email count
// @Tags sync
// @Produce json
// @Success 200 {object} syncStatusResponse
// @Failure 500 {object} map[string]string
// @Router /sync/status [get]
func (h *SyncHandler) GetSyncStatus(c echo.Context) error {
	var st imap.SyncStatus
	if h.syncer != nil {
		st = h.syncer.Status()
	} else {
		st = imap.SyncStatus{Accounts: []imap.AccountStatus{}}
	}

	var (
		total   int
		folders []store.SyncState
	)
	if h.store != nil {
		ctx := c.Request().Context()
		var err error
		total, err = h.store.CountEmails(ctx)
		if err != nil {
			return respondStoreError(c, "Failed to count emails", err)
		}
		folders, err = h.store.ListSyncStates(ctx)
		if err != nil {
			return respondStoreError(c, "Failed to load sync states", err)
		}
	}
	if folders == nil {
		folders = []store.SyncState{}
	}

	resp := syncStatusResponse{
		Running:     st.Running,
		Enabled:     st.Enabled,
		LastError:   st.LastError,
		Accounts:    st.Accounts,
		TotalEmails: total,
		Folders:     folders,
	}
	if st.LastStartedAt != nil {
		resp.LastStartedAt = st.LastStartedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if st.LastCompletedAt != nil {
		resp.LastCompletedAt = st.LastCompletedAt.UTC().Format("2006-01-02T15:04:05Z")
	}

	return c.JSON(http.StatusOK, resp)
}
