// Package config reads the API's settings from the environment.
package config

import (
	"crypto/ecdsa"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	netmail "net/mail"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the grace's zone loads on a host without zoneinfo

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/appleid"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/clientip"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/mail"
)

type Config struct {
	Addr                        string
	DatabaseURL                 string
	AppBaseURL                  string // links in emails are built only from this
	AllowedOrigins              []string
	GoogleClientIDs             []string
	AppleClientIDs              []string
	AndroidPackage              string
	MailDir                     string
	HIBPEnabled                 bool
	YouTubeAPIKey               string // empty: a suggestion needing YouTube answers 503
	YouTubeSearchDailyLimit     int    // search.list calls per Pacific day
	CurationMinApprovals        int
	CurationMaxDuration         time.Duration // the ceiling for a child of an older age band watching alone
	CurationYoungestMaxDuration time.Duration // the same for the youngest age band
	// The ceilings of a video watched with the family; the two above are
	// the ceilings of a child watching alone.
	CurationFamilyMaxDuration         time.Duration
	CurationFamilyYoungestMaxDuration time.Duration
	CurationLongFrom                  time.Duration // from this length a video counts as long
	CurationRevisitDays               int
	CatalogShelfSize                  int            // videos per theme on a child's shelf
	CurationReportThreshold           int            // distinct families' reports that hold a video
	SweepInterval                     time.Duration  // how often the sweep runs
	PackMaxDuration                   time.Duration  // the longest total of a pack's videos
	PackRowSize                       int            // packs in a child's row
	MigrateOnBoot                     bool           // the server applies pending migrations as it starts
	StaffMFARequired                  bool           // admin and moderator routes need an elevation
	StaffMFAKey                       []byte         // seals TOTP secrets; nil: the MFA routes answer 503
	TrustedProxies                    []netip.Prefix // peers whose X-Forwarded-For is believed
	// LegalGraceUntil is when the previous consent text stops counting as
	// accepted; zero means it does not count at all.
	LegalGraceUntil time.Time
	// TermsGraceUntil is the same for the previous terms of use. The two
	// texts change on their own dates, so each has its own last day.
	TermsGraceUntil time.Time

	SMTPHost         string // empty: mail goes to .eml files under MAIL_DIR
	SMTPPort         int    // 465 means implicit TLS
	SMTPUsername     string
	SMTPPassword     string         // never logged nor echoed in an error
	MailFrom         string         // a mailbox, e.g. "Telinha Segura <nao-responda@mail.example>"
	MailAllowed      mail.Allowlist // empty: everyone (staging confines it)
	MailPollInterval time.Duration  // how often the worker drains the outbox

	// Sign Apple client secrets; required with APPLE_CLIENT_IDS.
	AppleTeamID string
	AppleKeyID  string
	AppleKey    *ecdsa.PrivateKey
}

// legalGraceDefault is the last day the previous consent text counts,
// and termsGraceDefault the last day the previous terms of use do, giving
// the app that shows the new ones time to reach the stores.
const (
	legalGraceDefault = "2026-11-25"
	termsGraceDefault = "2026-12-08"
)

// Load reads the settings through getenv, where an empty value is unset.
func Load(getenv func(string) string) (Config, error) {
	return LoadLookup(func(k string) (string, bool) {
		v := getenv(k)
		return v, v != ""
	})
}

// ListenAddr is where the API listens: HTTP_ADDR when set; otherwise every
// interface at PORT, the name a platform gives the port it routes to;
// otherwise :8080. The healthcheck command reads it too, to probe the same
// port.
func ListenAddr(getenv func(string) string) (string, error) {
	if addr := getenv("HTTP_ADDR"); addr != "" {
		return addr, nil
	}
	port := getenv("PORT")
	if port == "" {
		return ":8080", nil
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return "", fmt.Errorf("config: PORT: %q is not a port number", port)
	}
	return ":" + port, nil
}

// trustedProxies reads the peers whose X-Forwarded-For is believed, from
// TRUSTED_PROXIES or from TRUSTED_PROXY, the name a platform gives it. Set to
// different lists, one of the two is a leftover: it refuses rather than
// guess which peers to trust.
func trustedProxies(getenv func(string) string) ([]netip.Prefix, error) {
	plural, err := clientip.ParseList(getenv("TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("config: TRUSTED_PROXIES: %w", err)
	}
	singular, err := clientip.ParseList(getenv("TRUSTED_PROXY"))
	if err != nil {
		return nil, fmt.Errorf("config: TRUSTED_PROXY: %w", err)
	}
	switch {
	case singular == nil:
		return plural, nil
	case plural == nil || slices.Equal(plural, singular):
		return singular, nil
	}
	return nil, errors.New("config: TRUSTED_PROXY and TRUSTED_PROXIES list different peers; set one of them")
}

// LoadLookup reads the settings through lookup, as os.LookupEnv answers:
// a setting may be present but empty, which LEGAL_GRACE_UNTIL and
// TERMS_GRACE_UNTIL tell apart from an unset one.
func LoadLookup(lookup func(string) (string, bool)) (Config, error) {
	getenv := func(k string) string {
		v, _ := lookup(k)
		return v
	}
	addr, err := ListenAddr(getenv)
	if err != nil {
		return Config{}, err
	}
	c := Config{
		Addr:           addr,
		DatabaseURL:    getenv("DATABASE_URL"),
		AppBaseURL:     strings.TrimRight(getenv("APP_BASE_URL"), "/"),
		MailDir:        orDefault(getenv("MAIL_DIR"), "tmp/mail"),
		HIBPEnabled:    getenv("HIBP_ENABLED") != "false",
		AndroidPackage: strings.TrimSpace(getenv("APP_ANDROID_PACKAGE")),
		YouTubeAPIKey:  strings.TrimSpace(getenv("YOUTUBE_API_KEY")),
	}
	c.AllowedOrigins = csv(getenv("ALLOWED_ORIGINS"))
	c.GoogleClientIDs = csv(getenv("GOOGLE_CLIENT_IDS"))
	c.AppleClientIDs = csv(getenv("APPLE_CLIENT_IDS"))
	if c.DatabaseURL == "" {
		return Config{}, errors.New("config: DATABASE_URL is required")
	}
	if c.AppBaseURL == "" {
		return Config{}, errors.New("config: APP_BASE_URL is required")
	}
	if len(c.AppleClientIDs) > 0 && c.AndroidPackage == "" {
		return Config{}, errors.New("config: APP_ANDROID_PACKAGE is required when APPLE_CLIENT_IDS is set")
	}
	if len(c.AppleClientIDs) > 0 {
		c.AppleTeamID = strings.TrimSpace(getenv("APPLE_TEAM_ID"))
		c.AppleKeyID = strings.TrimSpace(getenv("APPLE_KEY_ID"))
		for _, kv := range []struct{ name, v string }{
			{"APPLE_TEAM_ID", c.AppleTeamID}, {"APPLE_KEY_ID", c.AppleKeyID}, {"APPLE_PRIVATE_KEY", getenv("APPLE_PRIVATE_KEY")},
		} {
			if strings.TrimSpace(kv.v) == "" {
				return Config{}, fmt.Errorf("config: %s is required when APPLE_CLIENT_IDS is set", kv.name)
			}
		}
		if c.AppleKey, err = appleid.ParseKey(getenv("APPLE_PRIVATE_KEY")); err != nil {
			return Config{}, fmt.Errorf("config: APPLE_PRIVATE_KEY: %w", err) // ParseKey never quotes the key
		}
	}
	if c.LegalGraceUntil, err = graceSetting(lookup, "LEGAL_GRACE_UNTIL", legalGraceDefault); err != nil {
		return Config{}, err
	}
	if c.TermsGraceUntil, err = graceSetting(lookup, "TERMS_GRACE_UNTIL", termsGraceDefault); err != nil {
		return Config{}, err
	}
	if c.TrustedProxies, err = trustedProxies(getenv); err != nil {
		return Config{}, err
	}
	if c.YouTubeSearchDailyLimit, err = intSetting(getenv, "YOUTUBE_SEARCH_DAILY_LIMIT", 95, 1, math.MaxInt32); err != nil {
		return Config{}, err
	}
	if c.CurationMinApprovals, err = intSetting(getenv, "CURATION_MIN_APPROVALS", 2, 1, math.MaxInt32); err != nil {
		return Config{}, err
	}
	// The upper bound keeps days * 24h inside a time.Duration.
	if c.CurationRevisitDays, err = intSetting(getenv, "CURATION_REVISIT_DAYS", 180, 1, 36500); err != nil {
		return Config{}, err
	}
	if c.CurationMaxDuration, err = durationSetting(getenv, "CURATION_MAX_DURATION", 45*time.Minute); err != nil {
		return Config{}, err
	}
	if c.CurationYoungestMaxDuration, err = durationSetting(getenv, "CURATION_YOUNGEST_MAX_DURATION", 30*time.Minute); err != nil {
		return Config{}, err
	}
	if c.CurationLongFrom, err = durationSetting(getenv, "CURATION_LONG_FROM", 20*time.Minute); err != nil {
		return Config{}, err
	}
	if c.CurationYoungestMaxDuration > c.CurationMaxDuration {
		return Config{}, fmt.Errorf("config: CURATION_YOUNGEST_MAX_DURATION (%s) must not exceed CURATION_MAX_DURATION (%s)", c.CurationYoungestMaxDuration, c.CurationMaxDuration)
	}
	if c.CurationFamilyMaxDuration, err = durationSetting(getenv, "CURATION_FAMILY_MAX_DURATION", 120*time.Minute); err != nil {
		return Config{}, err
	}
	if c.CurationFamilyYoungestMaxDuration, err = durationSetting(getenv, "CURATION_FAMILY_YOUNGEST_MAX_DURATION", 60*time.Minute); err != nil {
		return Config{}, err
	}
	if c.CurationFamilyMaxDuration < c.CurationMaxDuration {
		return Config{}, fmt.Errorf("config: CURATION_FAMILY_MAX_DURATION (%s) must not be below CURATION_MAX_DURATION (%s)", c.CurationFamilyMaxDuration, c.CurationMaxDuration)
	}
	if c.CurationFamilyYoungestMaxDuration < c.CurationYoungestMaxDuration {
		return Config{}, fmt.Errorf("config: CURATION_FAMILY_YOUNGEST_MAX_DURATION (%s) must not be below CURATION_YOUNGEST_MAX_DURATION (%s)", c.CurationFamilyYoungestMaxDuration, c.CurationYoungestMaxDuration)
	}
	if c.CurationFamilyYoungestMaxDuration > c.CurationFamilyMaxDuration {
		return Config{}, fmt.Errorf("config: CURATION_FAMILY_YOUNGEST_MAX_DURATION (%s) must not exceed CURATION_FAMILY_MAX_DURATION (%s)", c.CurationFamilyYoungestMaxDuration, c.CurationFamilyMaxDuration)
	}
	if c.CurationLongFrom > c.CurationYoungestMaxDuration {
		return Config{}, fmt.Errorf("config: CURATION_LONG_FROM (%s) must not exceed CURATION_YOUNGEST_MAX_DURATION (%s)", c.CurationLongFrom, c.CurationYoungestMaxDuration)
	}
	if c.CatalogShelfSize, err = intSetting(getenv, "CATALOG_SHELF_SIZE", 12, 1, 50); err != nil {
		return Config{}, err
	}
	if c.CurationReportThreshold, err = intSetting(getenv, "CURATION_REPORT_THRESHOLD", 3, 1, math.MaxInt32); err != nil {
		return Config{}, err
	}
	if c.SweepInterval, err = durationSetting(getenv, "SWEEP_INTERVAL", time.Hour); err != nil {
		return Config{}, err
	}
	if c.SweepInterval < time.Minute || c.SweepInterval > 24*time.Hour {
		return Config{}, fmt.Errorf("config: SWEEP_INTERVAL must be from 1m to 24h, got %s", c.SweepInterval)
	}
	if c.PackMaxDuration, err = durationSetting(getenv, "PACK_MAX_DURATION", 20*time.Minute); err != nil {
		return Config{}, err
	}
	if c.PackRowSize, err = intSetting(getenv, "PACK_ROW_SIZE", 6, 1, 12); err != nil {
		return Config{}, err
	}
	// Off only when spelled "false": a deploy that never heard of the setting
	// keeps migrating at boot. A platform that runs "api migrate" as a release
	// command, before the new version starts, turns it off.
	c.MigrateOnBoot = getenv("MIGRATE_ON_BOOT") != "false"
	// The switch is off only when spelled "false", so a typo keeps admin
	// power behind the second factor. On without a
	// key would lock every admin out, so boot refuses it.
	c.StaffMFARequired = getenv("STAFF_MFA_REQUIRED") != "false"
	if c.StaffMFAKey, err = keySetting(getenv, "STAFF_MFA_KEY"); err != nil {
		return Config{}, err
	}
	if c.StaffMFARequired && c.StaffMFAKey == nil {
		return Config{}, errors.New("config: STAFF_MFA_KEY is required when STAFF_MFA_REQUIRED is true")
	}
	if c.MailAllowed, err = mail.ParseAllowlist(getenv("MAIL_ALLOWED_RECIPIENTS")); err != nil {
		return Config{}, fmt.Errorf("config: MAIL_ALLOWED_RECIPIENTS: %w", err)
	}
	if c.MailPollInterval, err = durationSetting(getenv, "MAIL_POLL_INTERVAL", 5*time.Second); err != nil {
		return Config{}, err
	}
	if c.MailPollInterval < time.Second || c.MailPollInterval > time.Minute {
		return Config{}, fmt.Errorf("config: MAIL_POLL_INTERVAL must be from 1s to 1m, got %s", c.MailPollInterval)
	}
	if c.SMTPHost = strings.TrimSpace(getenv("SMTP_HOST")); c.SMTPHost != "" {
		if err := c.loadSMTP(getenv); err != nil {
			return Config{}, err
		}
	}
	return c, nil
}

// loadSMTP reads the settings SMTP_HOST requires. No error carries
// SMTP_PASSWORD: it is a secret.
func (c *Config) loadSMTP(getenv func(string) string) error {
	var err error
	if c.SMTPPort, err = intSetting(getenv, "SMTP_PORT", 587, 1, 65535); err != nil {
		return err
	}
	c.SMTPUsername = strings.TrimSpace(getenv("SMTP_USERNAME"))
	c.SMTPPassword = getenv("SMTP_PASSWORD")
	c.MailFrom = strings.TrimSpace(getenv("MAIL_FROM"))
	for name, v := range map[string]string{"SMTP_USERNAME": c.SMTPUsername, "SMTP_PASSWORD": c.SMTPPassword, "MAIL_FROM": c.MailFrom} {
		if v == "" {
			return fmt.Errorf("config: %s is required when SMTP_HOST is set", name)
		}
	}
	if _, err := netmail.ParseAddress(c.MailFrom); err != nil {
		return fmt.Errorf("config: MAIL_FROM must be a mailbox such as \"Telinha Segura <nao-responda@mail.example.com>\"")
	}
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// csv splits a comma-separated list, dropping blanks.
func csv(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// DrainSeconds is how long a shutdown waits, in all, for the requests in
// flight (DRAIN_SECONDS, default 30, from 0 to 600). It is read apart from
// Load because only the shutdown needs it.
func DrainSeconds(getenv func(string) string) (int, error) {
	return intSetting(getenv, "DRAIN_SECONDS", 30, 0, 600)
}

// ShutdownDelaySeconds is the least time a shutdown keeps serving after
// readiness goes off, so whatever routes traffic stops sending it before the
// listener closes (SHUTDOWN_DELAY_SECONDS, default 5, from 0 to 600).
func ShutdownDelaySeconds(getenv func(string) string) (int, error) {
	return intSetting(getenv, "SHUTDOWN_DELAY_SECONDS", 5, 0, 600)
}

// intSetting reads an integer setting in [lo, hi], or def when unset.
func intSetting(getenv func(string) string, name string, def, lo, hi int) (int, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("config: %s must be an integer from %d to %d, got %q", name, lo, hi, v)
	}
	return n, nil
}

// durationSetting reads a positive Go duration ("20m"), or def when unset.
func durationSetting(getenv func(string) string, name string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive duration such as 20m, got %q", name, v)
	}
	return d, nil
}

// graceSetting reads a date (2026-11-25) as the end of that day in São
// Paulo, where the families are, or def when unset. Set but empty is the
// zero time: no grace.
func graceSetting(lookup func(string) (string, bool), name, def string) (time.Time, error) {
	v, ok := lookup(name)
	v = strings.TrimSpace(v)
	switch {
	case !ok:
		v = def
	case v == "":
		return time.Time{}, nil
	}
	saoPaulo, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.Time{}, fmt.Errorf("config: %s: load the São Paulo time zone: %w", name, err)
	}
	day, err := time.ParseInLocation(time.DateOnly, v, saoPaulo)
	if err != nil {
		return time.Time{}, fmt.Errorf("config: %s must be a date such as 2026-11-25, or empty for none, got %q", name, v)
	}
	return day.AddDate(0, 0, 1).UTC(), nil
}

// keySetting reads a 32-byte key in standard base64, or nil when unset.
// A set but malformed key stops the API from starting, even with the
// switch off, so a mistyped secret surfaces at deploy rather than as a
// quiet 503. The error never
// carries the value: it is a secret.
func keySetting(getenv func(string) string, name string) ([]byte, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return nil, nil
	}
	k, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(k) != 32 {
		return nil, fmt.Errorf("config: %s must be 32 bytes in standard base64 (openssl rand -base64 32)", name)
	}
	return k, nil
}
