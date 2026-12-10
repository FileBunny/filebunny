package config

import (
	"os"
	"reflect"
	"regexp"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	c, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxDownloads != 100 || c.MaxPendingUploads != 50 || !c.WKDProxy || c.MaxInboxes != 1000 ||
		c.InboxDefaultExpiry != 7*24*time.Hour || c.InboxMaxExpiry != 30*24*time.Hour || c.InboxMaxUploads != 100 || c.InboxMaxSize != 100<<20 ||
		c.Filebin || c.Uguu || c.Tmpfiles || c.Tempsh || c.Quax || c.Pomf2 || c.ProxyDailyBytes != 50<<30 ||
		c.SMTPFile != "" || c.PublicURL != "" || c.MailDaily != 500 || c.MailPerRecipient != 3 || c.MailPerFile != 3 ||
		c.ClientIPHeader != "" || !c.RateLimits || c.PowBits != 16 {
		t.Errorf("unexpected limits: %+v", c)
	}
	if c.MaxSize != 100<<20 || c.DefaultExpiry != 24*time.Hour || c.MaxExpiry != 7*24*time.Hour {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestOverrides(t *testing.T) {
	c, err := FromEnv(env(map[string]string{
		"FILEBUNNY_LISTEN":               "127.0.0.1:9000",
		"FILEBUNNY_DATA_DIR":             "/srv/fb",
		"FILEBUNNY_MAX_SIZE":             "1024",
		"FILEBUNNY_MAX_TOTAL_SIZE":       "4096",
		"FILEBUNNY_DEFAULT_EXPIRY":       "1h",
		"FILEBUNNY_MAX_EXPIRY":           "2h",
		"FILEBUNNY_MAX_DOWNLOADS":        "5",
		"FILEBUNNY_MAX_PENDING_UPLOADS":  "6",
		"FILEBUNNY_WKD_PROXY":            "false",
		"FILEBUNNY_MAX_INBOXES":          "7",
		"FILEBUNNY_INBOX_DEFAULT_EXPIRY": "1h",
		"FILEBUNNY_INBOX_MAX_EXPIRY":     "3h",
		"FILEBUNNY_INBOX_MAX_UPLOADS":    "8",
		"FILEBUNNY_INBOX_MAX_SIZE":       "2048",
		"FILEBUNNY_FILEBIN":              "true",
		"FILEBUNNY_UGUU":                 "true",
		"FILEBUNNY_TMPFILES":             "true",
		"FILEBUNNY_TEMPSH":               "true",
		"FILEBUNNY_QUAX":                 "true",
		"FILEBUNNY_POMF2":                "true",
		"FILEBUNNY_PROXY_DAILY_BYTES":    "512",
		"FILEBUNNY_SMTP_FILE":            "/run/secrets/smtp",
		"FILEBUNNY_PUBLIC_URL":           "https://filebunny.example/",
		"FILEBUNNY_MAIL_DAILY":           "9",
		"FILEBUNNY_MAIL_PER_RECIPIENT":   "2",
		"FILEBUNNY_MAIL_PER_FILE":        "1",
		"FILEBUNNY_CLIENT_IP_HEADER":     "X-FileBunny-Client",
		"FILEBUNNY_RATE_LIMITS":          "false",
		"FILEBUNNY_POW_BITS":             "0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.DataDir != "/srv/fb" || c.MaxSize != 1024 || c.MaxTotalSize != 4096 ||
		c.DefaultExpiry != time.Hour || c.MaxExpiry != 2*time.Hour || c.MaxDownloads != 5 || c.MaxPendingUploads != 6 || c.WKDProxy ||
		c.MaxInboxes != 7 || c.InboxDefaultExpiry != time.Hour || c.InboxMaxExpiry != 3*time.Hour || c.InboxMaxUploads != 8 || c.InboxMaxSize != 2048 ||
		!c.Filebin || !c.Uguu || !c.Tmpfiles || !c.Tempsh || !c.Quax || !c.Pomf2 || c.ProxyDailyBytes != 512 ||
		c.SMTPFile != "/run/secrets/smtp" || c.PublicURL != "https://filebunny.example" || c.MailDaily != 9 || c.MailPerRecipient != 2 || c.MailPerFile != 1 ||
		c.ClientIPHeader != "X-FileBunny-Client" || c.RateLimits || c.PowBits != 0 {
		t.Errorf("overrides not applied: %+v", c)
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"size not a number":    {"FILEBUNNY_MAX_SIZE": "100MB"},
		"size zero":            {"FILEBUNNY_MAX_SIZE": "0"},
		"bad duration":         {"FILEBUNNY_MAX_EXPIRY": "7d"},
		"negative duration":    {"FILEBUNNY_CLEANUP_INTERVAL": "-1m"},
		"default exceeds max":  {"FILEBUNNY_DEFAULT_EXPIRY": "200h"},
		"size exceeds total":   {"FILEBUNNY_MAX_TOTAL_SIZE": "1000"},
		"default below min":    {"FILEBUNNY_DEFAULT_EXPIRY": "30s"},
		"downloads zero":       {"FILEBUNNY_MAX_DOWNLOADS": "0"},
		"pending not number":   {"FILEBUNNY_MAX_PENDING_UPLOADS": "many"},
		"wkd not a bool":       {"FILEBUNNY_WKD_PROXY": "maybe"},
		"filebin not a bool":   {"FILEBUNNY_FILEBIN": "yes please"},
		"proxy bytes zero":     {"FILEBUNNY_PROXY_DAILY_BYTES": "0"},
		"inbox expiry order":   {"FILEBUNNY_INBOX_DEFAULT_EXPIRY": "800h"},
		"public url http":      {"FILEBUNNY_PUBLIC_URL": "http://filebunny.example"},
		"public url path":      {"FILEBUNNY_PUBLIC_URL": "https://filebunny.example/x"},
		"public url query":     {"FILEBUNNY_PUBLIC_URL": "https://filebunny.example/?a=b"},
		"mail daily zero":      {"FILEBUNNY_MAIL_DAILY": "0"},
		"pow bits too high":    {"FILEBUNNY_POW_BITS": "25"},
		"pow bits negative":    {"FILEBUNNY_POW_BITS": "-1"},
		"ip header with colon": {"FILEBUNNY_CLIENT_IP_HEADER": "X-A: b"},
		"inbox size > total":   {"FILEBUNNY_INBOX_MAX_SIZE": "1000", "FILEBUNNY_MAX_TOTAL_SIZE": "999", "FILEBUNNY_MAX_SIZE": "10"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := FromEnv(env(m)); err == nil {
				t.Error("expected error")
			}
		})
	}
}

// compose.yaml repeats defaults as ${FILEBUNNY_X:-value}; they must be
// the defaults here, or a Compose install runs other limits than the docs
// say (v0.11.0-rc.5 ran 18 bits of proof of work instead of 16).
func TestComposeDefaultsMatch(t *testing.T) {
	data, err := os.ReadFile("../../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^\s+(FILEBUNNY_\w+): \$\{(FILEBUNNY_\w+):-([^}]*)\}\s*$`)
	found := 0
	for _, m := range re.FindAllStringSubmatch(string(data), -1) {
		if m[1] != m[2] {
			continue
		}
		found++
		got, err := FromEnv(env(map[string]string{m[1]: m[3]}))
		if err != nil {
			t.Errorf("%s=%s: %v", m[1], m[3], err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("compose.yaml default %s=%s differs from the default in config.go", m[1], m[3])
		}
	}
	if found < 10 {
		t.Fatalf("found only %d defaults in compose.yaml; did its format change?", found)
	}
}
