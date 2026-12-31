// @title Voyage API
// @version 1.0
// @description A self-hosted travel plan aggregator backed by SQLite FTS5 and built-in IMAP sync
// @termsOfService http://swagger.io/terms/

// @contact.name API Support
// @contact.email support@example.com

// @license.name MIT
// @license.url https://opensource.org/licenses/MIT

// @host localhost:8181
// @BasePath /api/v1
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"strings"
	"syscall"
	"time"

	scalar "github.com/MarceloPetrucio/go-scalar-api-reference"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	_ "github.com/zachatrocity/voyage/docs" // Import generated docs
	"github.com/zachatrocity/voyage/internal/api/handlers"
	voyagemiddleware "github.com/zachatrocity/voyage/internal/api/middleware"
	"github.com/zachatrocity/voyage/internal/classifier"
	"github.com/zachatrocity/voyage/internal/config"
	voyageimap "github.com/zachatrocity/voyage/internal/imap"
	"github.com/zachatrocity/voyage/internal/store"
)

type syncStoreAdapter struct {
	s *store.Store
}

func (a *syncStoreAdapter) GetSyncCursor(ctx context.Context, accountID, folder string) (uint32, uint32, error) {
	st, err := a.s.GetSyncState(ctx, accountID, folder)
	if err != nil {
		return 0, 0, err
	}
	return st.UIDValidity, st.LastUID, nil
}

func (a *syncStoreAdapter) SaveSyncCursor(ctx context.Context, accountID, folder string, uidValidity, lastUID uint32, syncedDelta int, syncErr string) error {
	existing, err := a.s.GetSyncState(ctx, accountID, folder)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return a.s.SaveSyncState(ctx, store.SyncState{
		AccountID:   accountID,
		Folder:      folder,
		UIDValidity: uidValidity,
		LastUID:     lastUID,
		LastSyncAt:  &now,
		LastError:   syncErr,
		SyncedCount: existing.SyncedCount + syncedDelta,
	})
}

func (a *syncStoreAdapter) UpsertSyncedEmail(ctx context.Context, e voyageimap.ParsedEmail) error {
	return a.s.UpsertEmail(ctx, store.EmailInput{
		MessageID:   e.MessageID,
		AccountID:   e.AccountID,
		Folder:      e.Folder,
		UID:         e.UID,
		ThreadID:    e.ThreadID,
		Date:        e.Date,
		From:        e.From,
		Subject:     e.Subject,
		BodyPreview: e.BodyPreview,
		BodyText:    e.BodyText,
		BodyHTML:    e.BodyHTML,
		Category:    e.Category,
		Tags:        e.Tags,
	})
}

func main() {
	seedFlag := flag.Bool("seed", false, "seed sample travel emails and trips if the database is empty")
	syncOnceFlag := flag.Bool("sync-once", false, "run a single IMAP sync cycle and exit")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	apiKeyStatus := "disabled"
	if cfg.APIKey != "" {
		apiKeyStatus = "enabled (set)"
	}
	log.Printf("Voyage config: port=%s db=%s classifiers=%s sync_interval=%s imap_accounts=%d api_key=%s",
		cfg.Port, cfg.DBPath, cfg.ClassifiersPath, cfg.SyncInterval, len(cfg.Accounts), apiKeyStatus)

	// Initialize SQLite store
	dbStore, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("Failed to open SQLite store at %s: %v", cfg.DBPath, err)
	}
	defer func() {
		if err := dbStore.Close(); err != nil {
			log.Printf("Error closing SQLite store: %v", err)
		}
	}()

	// Configure email classifier rules
	classifier.SetConfigPath(cfg.ClassifiersPath)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *seedFlag {
		if err := dbStore.SeedDemoData(ctx); err != nil {
			log.Fatalf("Failed to seed demo data: %v", err)
		}
		log.Printf("Demo data seed check complete")
	}

	// Initialize IMAP syncer
	imapClient := voyageimap.NewClient()
	syncer := voyageimap.NewSyncer(cfg.Accounts, imapClient, &syncStoreAdapter{s: dbStore}, cfg.SyncInterval)

	if *syncOnceFlag {
		if len(cfg.Accounts) == 0 {
			log.Fatalf("No IMAP accounts configured for --sync-once")
		}
		log.Printf("Running one-shot IMAP sync across %d account(s)...", len(cfg.Accounts))
		if err := syncer.SyncOnce(ctx); err != nil {
			log.Fatalf("IMAP sync completed with error: %v", err)
		}
		count, _ := dbStore.CountEmails(ctx)
		log.Printf("One-shot sync complete (total stored emails: %d)", count)
		return
	}

	if len(cfg.Accounts) > 0 {
		log.Printf("Starting background IMAP syncer for %d account(s)", len(cfg.Accounts))
		syncer.Start(ctx)
	} else {
		log.Printf("No IMAP accounts configured (set VOYAGE_IMAP_HOST/VOYAGE_IMAP_USER or VOYAGE_IMAP_ACCOUNTS_FILE, or run with --seed)")
	}

	// Initialize HTTP handlers
	emailHandler := handlers.NewEmailHandler(dbStore)
	tripHandler := handlers.NewTripHandler(dbStore)
	classifierHandler := handlers.NewClassifierHandler(dbStore)
	syncHandler := handlers.NewSyncHandler(syncer, dbStore)

	e := echo.New()
	e.HideBanner = true

	// Middleware
	e.Use(middleware.Logger())
	e.Use(middleware.Recover())

	// CORS configuration
	origins := []string{"*"}
	if cfg.AllowedOrigins != "" {
		origins = strings.Split(cfg.AllowedOrigins, ",")
	}
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: origins,
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{echo.HeaderContentType, echo.HeaderAccept, "X-API-Key", "Authorization"},
	}))

	// Serve Swagger JSON file
	e.Static("/swagger", "./docs")

	// Scalar API documentation endpoint
	e.GET("/docs", func(c echo.Context) error {
		htmlContent, err := scalar.ApiReferenceHTML(&scalar.Options{
			SpecURL: "docs/swagger.json",
			CustomOptions: scalar.CustomOptions{
				PageTitle: "Voyage API Documentation",
			},
			DarkMode: true,
		})
		if err != nil {
			log.Printf("Error generating API documentation: %v", err)
			return c.String(http.StatusInternalServerError, fmt.Sprintf("Failed to generate API documentation: %v", err))
		}
		return c.HTML(http.StatusOK, htmlContent)
	})

	// Public health check
	e.GET("/health", emailHandler.HealthCheck)

	// API v1 group
	v1 := e.Group("/api/v1")
	v1.Use(voyagemiddleware.APIKeyMiddleware(cfg.APIKey))
	{
		// Search & email endpoints
		v1.GET("/search", emailHandler.Search)
		v1.GET("/emails/travel", emailHandler.ListTravelEmails)
		v1.GET("/email/:id", emailHandler.GetEmail)
		v1.GET("/email/:id/content", emailHandler.GetEmailContent)
		v1.POST("/email/:id/tags/:tag", emailHandler.TagEmail)

		// Classifier endpoints
		v1.GET("/classifiers", classifierHandler.GetClassifiers)
		v1.PUT("/classifiers", classifierHandler.UpdateClassifiers)
		v1.POST("/classifiers/reset", classifierHandler.ResetClassifiers)

		// Trip endpoints
		v1.GET("/trips", tripHandler.ListTrips)
		v1.POST("/trips", tripHandler.CreateTrip)
		v1.DELETE("/trips/:id", tripHandler.DeleteTrip)
		v1.GET("/trips/:id/emails", tripHandler.ListTripEmails)
		v1.POST("/email/:id/trip/:tripId", tripHandler.AssociateTripEmail)

		// Sync endpoints
		v1.POST("/sync", syncHandler.TriggerSync)
		v1.GET("/sync/status", syncHandler.GetSyncStatus)
	}

	// Graceful shutdown on SIGINT/SIGTERM
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := e.Shutdown(shutdownCtx); err != nil {
			log.Printf("HTTP server shutdown error: %v", err)
		}
	}()

	log.Printf("Starting Voyage API server on port %s", cfg.Port)
	if err := e.Start(":" + cfg.Port); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Failed to start server: %v", err)
	}
}
