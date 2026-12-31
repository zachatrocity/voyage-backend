package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultPort            = "8181"
	DefaultDBPath          = "./voyage.db"
	DefaultClassifiersPath = "./configs/classifiers.yaml"
	DefaultSyncInterval    = 15 * time.Minute
	DefaultIMAPPort        = 993
	DefaultLookbackDays    = 365
	DefaultMaxMessages     = 500
)

// IMAPAccount configures a single IMAP mailbox to sync.
type IMAPAccount struct {
	ID           string   `yaml:"id" json:"id"`
	Host         string   `yaml:"host" json:"host"`
	Port         int      `yaml:"port" json:"port"`
	Username     string   `yaml:"username" json:"username"`
	Password     string   `yaml:"password" json:"-"`
	PasswordFile string   `yaml:"password_file" json:"-"`
	PasswordEnv  string   `yaml:"password_env" json:"-"`
	Folders      []string `yaml:"folders" json:"folders"`
	LookbackDays int      `yaml:"lookback_days" json:"lookback_days"`
	MaxMessages  int      `yaml:"max_messages" json:"max_messages"`
	TLS          bool     `yaml:"tls" json:"tls"`

	tlsExplicit bool
}

// String returns a safe summary of the account without secrets.
func (a IMAPAccount) String() string {
	return fmt.Sprintf(
		"IMAPAccount{ID:%q Host:%q Port:%d Username:%q Folders:%v LookbackDays:%d MaxMessages:%d TLS:%t}",
		a.ID, a.Host, a.Port, a.Username, a.Folders, a.LookbackDays, a.MaxMessages, a.TLS,
	)
}

// GoString prevents leaking credentials via %#v formatting.
func (a IMAPAccount) GoString() string {
	return a.String()
}

// UnmarshalYAML decodes an IMAPAccount while tracking whether tls was explicitly specified.
func (a *IMAPAccount) UnmarshalYAML(value *yaml.Node) error {
	type rawAccount struct {
		ID           string   `yaml:"id"`
		Host         string   `yaml:"host"`
		Port         int      `yaml:"port"`
		Username     string   `yaml:"username"`
		Password     string   `yaml:"password"`
		PasswordFile string   `yaml:"password_file"`
		PasswordEnv  string   `yaml:"password_env"`
		Folders      []string `yaml:"folders"`
		LookbackDays int      `yaml:"lookback_days"`
		MaxMessages  int      `yaml:"max_messages"`
		TLS          *bool    `yaml:"tls"`
	}

	var raw rawAccount
	if err := value.Decode(&raw); err != nil {
		return err
	}

	a.ID = raw.ID
	a.Host = raw.Host
	a.Port = raw.Port
	a.Username = raw.Username
	a.Password = raw.Password
	a.PasswordFile = raw.PasswordFile
	a.PasswordEnv = raw.PasswordEnv
	a.Folders = raw.Folders
	a.LookbackDays = raw.LookbackDays
	a.MaxMessages = raw.MaxMessages
	if raw.TLS != nil {
		a.TLS = *raw.TLS
		a.tlsExplicit = true
	} else {
		a.TLS = false
		a.tlsExplicit = false
	}

	return nil
}

// Config holds the runtime configuration for the Voyage API and IMAP syncer.
type Config struct {
	Port            string        `json:"port"`
	AllowedOrigins  string        `json:"allowed_origins"`
	DBPath          string        `json:"db_path"`
	ClassifiersPath string        `json:"classifiers_path"`
	APIKey          string        `json:"-"`
	SyncInterval    time.Duration `json:"sync_interval"`
	Accounts        []IMAPAccount `json:"accounts"`
}

// String returns a safe summary of Config without secrets.
func (c Config) String() string {
	return fmt.Sprintf(
		"Config{Port:%q AllowedOrigins:%q DBPath:%q ClassifiersPath:%q SyncInterval:%s Accounts:%v}",
		c.Port, c.AllowedOrigins, c.DBPath, c.ClassifiersPath, c.SyncInterval, c.Accounts,
	)
}

// GoString prevents leaking API keys or account passwords via %#v formatting.
func (c Config) GoString() string {
	return c.String()
}

// Load reads Voyage configuration from environment variables and optional YAML/JSON account files.
func Load() (Config, error) {
	cfg := Config{
		Port:            envOrDefault("VOYAGE_PORT", DefaultPort),
		AllowedOrigins:  strings.TrimSpace(os.Getenv("VOYAGE_ALLOWED_ORIGINS")),
		DBPath:          envOrDefault("VOYAGE_DB_PATH", DefaultDBPath),
		ClassifiersPath: envOrDefault("VOYAGE_CLASSIFIERS", DefaultClassifiersPath),
		APIKey:          strings.TrimSpace(os.Getenv("VOYAGE_API_KEY")),
		SyncInterval:    DefaultSyncInterval,
	}

	if rawInterval := strings.TrimSpace(os.Getenv("VOYAGE_SYNC_INTERVAL")); rawInterval != "" {
		d, err := time.ParseDuration(rawInterval)
		if err != nil {
			return Config{}, fmt.Errorf("invalid VOYAGE_SYNC_INTERVAL %q: %w", rawInterval, err)
		}
		if d <= 0 {
			return Config{}, fmt.Errorf("VOYAGE_SYNC_INTERVAL must be positive, got %s", d)
		}
		cfg.SyncInterval = d
	}

	if accountsFile := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_ACCOUNTS_FILE")); accountsFile != "" {
		fileAccounts, err := loadAccountsFile(accountsFile)
		if err != nil {
			return Config{}, fmt.Errorf("load VOYAGE_IMAP_ACCOUNTS_FILE %q: %w", accountsFile, err)
		}
		cfg.Accounts = append(cfg.Accounts, fileAccounts...)
	}

	envAcct, hasEnvAcct, err := loadEnvAccount()
	if err != nil {
		return Config{}, err
	}
	if hasEnvAcct {
		cfg.Accounts = append(cfg.Accounts, envAcct)
	}

	for i := range cfg.Accounts {
		if err := normalizeAndResolveAccount(&cfg.Accounts[i]); err != nil {
			return Config{}, fmt.Errorf("imap account[%d] (%s): %w", i, cfg.Accounts[i].ID, err)
		}
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadAccountsFile(path string) ([]IMAPAccount, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil, nil
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}

	root := doc.Content[0]
	switch root.Kind {
	case yaml.SequenceNode:
		var accounts []IMAPAccount
		if err := root.Decode(&accounts); err != nil {
			return nil, err
		}
		return accounts, nil
	case yaml.MappingNode:
		var wrapper struct {
			Accounts []IMAPAccount `yaml:"accounts"`
		}
		if err := root.Decode(&wrapper); err != nil {
			return nil, err
		}
		return wrapper.Accounts, nil
	default:
		return nil, errors.New("expected YAML/JSON list of accounts or object with 'accounts' key")
	}
}

func loadEnvAccount() (IMAPAccount, bool, error) {
	host := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_HOST"))
	user := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_USER"))
	if host == "" || user == "" {
		return IMAPAccount{}, false, nil
	}

	acct := IMAPAccount{
		ID:           strings.TrimSpace(os.Getenv("VOYAGE_IMAP_ID")),
		Host:         host,
		Port:         DefaultIMAPPort,
		Username:     user,
		Password:     os.Getenv("VOYAGE_IMAP_PASSWORD"),
		PasswordFile: strings.TrimSpace(os.Getenv("VOYAGE_IMAP_PASSWORD_FILE")),
		LookbackDays: DefaultLookbackDays,
		MaxMessages:  DefaultMaxMessages,
	}

	if rawPort := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_PORT")); rawPort != "" {
		p, err := strconv.Atoi(rawPort)
		if err != nil || p <= 0 {
			return IMAPAccount{}, false, fmt.Errorf("invalid VOYAGE_IMAP_PORT %q", rawPort)
		}
		acct.Port = p
	}

	if rawTLS := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_TLS")); rawTLS != "" {
		b, err := strconv.ParseBool(rawTLS)
		if err != nil {
			return IMAPAccount{}, false, fmt.Errorf("invalid VOYAGE_IMAP_TLS %q: %w", rawTLS, err)
		}
		acct.TLS = b
		acct.tlsExplicit = true
	}

	if rawFolders := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_FOLDERS")); rawFolders != "" {
		acct.Folders = splitCommaList(rawFolders)
	}

	if rawLookback := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_LOOKBACK_DAYS")); rawLookback != "" {
		days, err := strconv.Atoi(rawLookback)
		if err != nil {
			return IMAPAccount{}, false, fmt.Errorf("invalid VOYAGE_IMAP_LOOKBACK_DAYS %q: %w", rawLookback, err)
		}
		acct.LookbackDays = days
	}

	if rawMax := strings.TrimSpace(os.Getenv("VOYAGE_IMAP_MAX_MESSAGES")); rawMax != "" {
		maxMsgs, err := strconv.Atoi(rawMax)
		if err != nil {
			return IMAPAccount{}, false, fmt.Errorf("invalid VOYAGE_IMAP_MAX_MESSAGES %q: %w", rawMax, err)
		}
		acct.MaxMessages = maxMsgs
	}

	return acct, true, nil
}

func normalizeAndResolveAccount(acct *IMAPAccount) error {
	acct.ID = strings.TrimSpace(acct.ID)
	acct.Host = strings.TrimSpace(acct.Host)
	acct.Username = strings.TrimSpace(acct.Username)
	acct.PasswordFile = strings.TrimSpace(acct.PasswordFile)
	acct.PasswordEnv = strings.TrimSpace(acct.PasswordEnv)

	if acct.Host == "" {
		return errors.New("host is required")
	}
	if acct.Username == "" {
		return errors.New("username is required")
	}

	if acct.ID == "" {
		acct.ID = acct.Username
	}

	portUnset := acct.Port <= 0
	if portUnset {
		acct.Port = DefaultIMAPPort
	}

	if !acct.tlsExplicit && (portUnset || acct.Port == DefaultIMAPPort) {
		acct.TLS = true
	}

	if acct.LookbackDays <= 0 {
		acct.LookbackDays = DefaultLookbackDays
	}
	if acct.MaxMessages <= 0 {
		acct.MaxMessages = DefaultMaxMessages
	}

	cleanedFolders := make([]string, 0, len(acct.Folders))
	for _, f := range acct.Folders {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			cleanedFolders = append(cleanedFolders, trimmed)
		}
	}
	if len(cleanedFolders) == 0 {
		if isGmailHost(acct.Host) {
			cleanedFolders = []string{"[Gmail]/All Mail"}
		} else {
			cleanedFolders = []string{"INBOX"}
		}
	}
	acct.Folders = cleanedFolders

	if acct.Password == "" && acct.PasswordEnv != "" {
		acct.Password = os.Getenv(acct.PasswordEnv)
	}
	if acct.Password == "" && acct.PasswordFile != "" {
		raw, err := os.ReadFile(acct.PasswordFile)
		if err != nil {
			return fmt.Errorf("read password_file %q: %w", acct.PasswordFile, err)
		}
		acct.Password = strings.Trim(string(raw), "\r\n")
	}

	return nil
}

func isGmailHost(host string) bool {
	return strings.Contains(strings.ToLower(host), "gmail.com")
}

func splitCommaList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
