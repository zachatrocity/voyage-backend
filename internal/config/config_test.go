package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func clearVoyageEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"VOYAGE_PORT",
		"VOYAGE_ALLOWED_ORIGINS",
		"VOYAGE_DB_PATH",
		"VOYAGE_CLASSIFIERS",
		"VOYAGE_API_KEY",
		"VOYAGE_SYNC_INTERVAL",
		"VOYAGE_IMAP_ACCOUNTS_FILE",
		"VOYAGE_IMAP_ID",
		"VOYAGE_IMAP_HOST",
		"VOYAGE_IMAP_PORT",
		"VOYAGE_IMAP_TLS",
		"VOYAGE_IMAP_USER",
		"VOYAGE_IMAP_PASSWORD",
		"VOYAGE_IMAP_PASSWORD_FILE",
		"VOYAGE_IMAP_FOLDERS",
		"VOYAGE_IMAP_LOOKBACK_DAYS",
		"VOYAGE_IMAP_MAX_MESSAGES",
	}
	for _, k := range keys {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearVoyageEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Port != "8181" {
		t.Errorf("Port = %q, want %q", cfg.Port, "8181")
	}
	if cfg.DBPath != "./voyage.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "./voyage.db")
	}
	if cfg.ClassifiersPath != "./configs/classifiers.yaml" {
		t.Errorf("ClassifiersPath = %q, want %q", cfg.ClassifiersPath, "./configs/classifiers.yaml")
	}
	if cfg.SyncInterval != 15*time.Minute {
		t.Errorf("SyncInterval = %v, want %v", cfg.SyncInterval, 15*time.Minute)
	}
	if len(cfg.Accounts) != 0 {
		t.Errorf("Accounts = %d, want 0", len(cfg.Accounts))
	}
}

func TestLoadSingleAccountEnvAndGmailDefaultFolder(t *testing.T) {
	clearVoyageEnv(t)

	t.Setenv("VOYAGE_PORT", "9090")
	t.Setenv("VOYAGE_ALLOWED_ORIGINS", "https://voyage.example.com")
	t.Setenv("VOYAGE_DB_PATH", "/data/voyage.db")
	t.Setenv("VOYAGE_API_KEY", "super-secret-api-key")
	t.Setenv("VOYAGE_SYNC_INTERVAL", "5m")
	t.Setenv("VOYAGE_IMAP_HOST", "imap.gmail.com")
	t.Setenv("VOYAGE_IMAP_USER", "traveler@gmail.com")
	t.Setenv("VOYAGE_IMAP_PASSWORD", "app-password-123")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Port != "9090" {
		t.Errorf("Port = %q, want 9090", cfg.Port)
	}
	if cfg.AllowedOrigins != "https://voyage.example.com" {
		t.Errorf("AllowedOrigins = %q", cfg.AllowedOrigins)
	}
	if cfg.DBPath != "/data/voyage.db" {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.APIKey != "super-secret-api-key" {
		t.Errorf("APIKey = %q", cfg.APIKey)
	}
	if cfg.SyncInterval != 5*time.Minute {
		t.Errorf("SyncInterval = %v, want 5m", cfg.SyncInterval)
	}
	if len(cfg.Accounts) != 1 {
		t.Fatalf("len(Accounts) = %d, want 1", len(cfg.Accounts))
	}

	acct := cfg.Accounts[0]
	if acct.ID != "traveler@gmail.com" {
		t.Errorf("ID = %q, want traveler@gmail.com", acct.ID)
	}
	if acct.Port != 993 {
		t.Errorf("Port = %d, want 993", acct.Port)
	}
	if !acct.TLS {
		t.Errorf("TLS = false, want true")
	}
	if acct.LookbackDays != 365 {
		t.Errorf("LookbackDays = %d, want 365", acct.LookbackDays)
	}
	if acct.MaxMessages != 500 {
		t.Errorf("MaxMessages = %d, want 500", acct.MaxMessages)
	}
	if acct.Password != "app-password-123" {
		t.Errorf("Password = %q, want app-password-123", acct.Password)
	}
	wantFolders := []string{"[Gmail]/All Mail"}
	if !reflect.DeepEqual(acct.Folders, wantFolders) {
		t.Errorf("Folders = %v, want %v", acct.Folders, wantFolders)
	}

	// Ensure secrets are never exposed via JSON or String formatting.
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal(cfg): %v", err)
	}
	if strings.Contains(string(encoded), "app-password-123") || strings.Contains(string(encoded), "super-secret-api-key") {
		t.Errorf("JSON output leaked secrets: %s", string(encoded))
	}
	formatted := fmt.Sprintf("%v %#v %s", cfg, acct, acct.String())
	if strings.Contains(formatted, "app-password-123") || strings.Contains(formatted, "super-secret-api-key") {
		t.Errorf("String/GoString output leaked secrets: %s", formatted)
	}
}

func TestLoadPasswordFileAndPurelymailDefaultFolder(t *testing.T) {
	clearVoyageEnv(t)

	pwPath := filepath.Join(t.TempDir(), "purelymail.pw")
	if err := os.WriteFile(pwPath, []byte("purely-secret-pw\r\n"), 0o600); err != nil {
		t.Fatalf("write password file: %v", err)
	}

	t.Setenv("VOYAGE_IMAP_HOST", "imap.purelymail.com")
	t.Setenv("VOYAGE_IMAP_USER", "zach@example.org")
	t.Setenv("VOYAGE_IMAP_PASSWORD_FILE", pwPath)
	t.Setenv("VOYAGE_IMAP_LOOKBACK_DAYS", "90")
	t.Setenv("VOYAGE_IMAP_MAX_MESSAGES", "250")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if len(cfg.Accounts) != 1 {
		t.Fatalf("len(Accounts) = %d, want 1", len(cfg.Accounts))
	}

	acct := cfg.Accounts[0]
	if acct.Password != "purely-secret-pw" {
		t.Errorf("Password = %q, want purely-secret-pw", acct.Password)
	}
	if acct.LookbackDays != 90 {
		t.Errorf("LookbackDays = %d, want 90", acct.LookbackDays)
	}
	if acct.MaxMessages != 250 {
		t.Errorf("MaxMessages = %d, want 250", acct.MaxMessages)
	}
	wantFolders := []string{"INBOX"}
	if !reflect.DeepEqual(acct.Folders, wantFolders) {
		t.Errorf("Folders = %v, want %v", acct.Folders, wantFolders)
	}
}

func TestLoadMultiAccountYAMLFile(t *testing.T) {
	clearVoyageEnv(t)

	dir := t.TempDir()
	pwPath := filepath.Join(dir, "gmail.pw")
	if err := os.WriteFile(pwPath, []byte("file-pass\n"), 0o600); err != nil {
		t.Fatalf("write password file: %v", err)
	}

	t.Setenv("PURELYMAIL_TEST_PW", "env-pass")

	yamlContent := fmt.Sprintf(`accounts:
  - id: personal-gmail
    host: imap.gmail.com
    username: me@gmail.com
    password_file: %s
  - host: imap.purelymail.com
    port: 993
    username: me@customdomain.dev
    password_env: PURELYMAIL_TEST_PW
    folders:
      - INBOX
      - Travel
    lookback_days: 180
    max_messages: 1000
  - id: local-plain
    host: 127.0.0.1
    port: 1143
    username: dev@localhost
    password: dev-password
    tls: false
`, pwPath)

	accountsPath := filepath.Join(dir, "accounts.yaml")
	if err := os.WriteFile(accountsPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write accounts yaml: %v", err)
	}

	t.Setenv("VOYAGE_IMAP_ACCOUNTS_FILE", accountsPath)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if len(cfg.Accounts) != 3 {
		t.Fatalf("len(Accounts) = %d, want 3", len(cfg.Accounts))
	}

	// Account 0: Gmail with password_file and defaults
	a0 := cfg.Accounts[0]
	if a0.ID != "personal-gmail" || a0.Port != 993 || !a0.TLS || a0.Password != "file-pass" {
		t.Errorf("unexpected account[0]: id=%q port=%d tls=%v pw=%q", a0.ID, a0.Port, a0.TLS, a0.Password)
	}
	if !reflect.DeepEqual(a0.Folders, []string{"[Gmail]/All Mail"}) {
		t.Errorf("account[0].Folders = %v, want [[Gmail]/All Mail]", a0.Folders)
	}

	// Account 1: Purelymail with password_env, default ID=Username, explicit folders
	a1 := cfg.Accounts[1]
	if a1.ID != "me@customdomain.dev" || a1.Port != 993 || !a1.TLS || a1.Password != "env-pass" {
		t.Errorf("unexpected account[1]: id=%q port=%d tls=%v pw=%q", a1.ID, a1.Port, a1.TLS, a1.Password)
	}
	if !reflect.DeepEqual(a1.Folders, []string{"INBOX", "Travel"}) {
		t.Errorf("account[1].Folders = %v, want [INBOX Travel]", a1.Folders)
	}
	if a1.LookbackDays != 180 || a1.MaxMessages != 1000 {
		t.Errorf("account[1] limits = (%d, %d), want (180, 1000)", a1.LookbackDays, a1.MaxMessages)
	}

	// Account 2: explicit non-TLS port
	a2 := cfg.Accounts[2]
	if a2.Port != 1143 || a2.TLS {
		t.Errorf("account[2] port=%d tls=%v, want 1143/false", a2.Port, a2.TLS)
	}
	if !reflect.DeepEqual(a2.Folders, []string{"INBOX"}) {
		t.Errorf("account[2].Folders = %v, want [INBOX]", a2.Folders)
	}
}

func TestLoadTopLevelListYAMLAndEnvAppend(t *testing.T) {
	clearVoyageEnv(t)

	dir := t.TempDir()
	yamlContent := `- id: acct-a
  host: imap.purelymail.com
  username: a@example.com
  password: pw-a
`
	accountsPath := filepath.Join(dir, "accounts.yaml")
	if err := os.WriteFile(accountsPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write accounts yaml: %v", err)
	}

	t.Setenv("VOYAGE_IMAP_ACCOUNTS_FILE", accountsPath)
	t.Setenv("VOYAGE_IMAP_HOST", "imap.gmail.com")
	t.Setenv("VOYAGE_IMAP_USER", "b@gmail.com")
	t.Setenv("VOYAGE_IMAP_PASSWORD", "pw-b")
	t.Setenv("VOYAGE_IMAP_FOLDERS", "INBOX, Trips ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if len(cfg.Accounts) != 2 {
		t.Fatalf("len(Accounts) = %d, want 2", len(cfg.Accounts))
	}
	if cfg.Accounts[0].ID != "acct-a" {
		t.Errorf("account[0].ID = %q, want acct-a", cfg.Accounts[0].ID)
	}
	if cfg.Accounts[1].ID != "b@gmail.com" {
		t.Errorf("account[1].ID = %q, want b@gmail.com", cfg.Accounts[1].ID)
	}
	if !reflect.DeepEqual(cfg.Accounts[1].Folders, []string{"INBOX", "Trips"}) {
		t.Errorf("account[1].Folders = %v, want [INBOX Trips]", cfg.Accounts[1].Folders)
	}
}
