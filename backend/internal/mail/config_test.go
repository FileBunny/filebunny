package mail_test

import (
	"strings"
	"testing"

	"github.com/FileBunny/filebunny/backend/internal/mail"
)

// Errors in the configuration point to the place, never quote a value: the
// file holds passwords and API keys.
func TestParseConfigErrors(t *testing.T) {
	const secret = "s3cret-Key"
	for _, tc := range []struct {
		name, in, want string
	}{
		{"syntax", "{\n  \"from\": \"noreply@example.org\",\n  \"relays\": [ {\"password\": \"" + secret + "\" ]\n}", "line 3, column"},
		{"trailing comma", "{\"from\":\"noreply@example.org\",\"relays\":[],}", "line 1, column 44"},
		{"type", "{\"from\":\"noreply@example.org\",\n\"relays\":[{\"name\":\"a\",\"password\":\"" + secret + "\",\"daily_limit\":\"100\"}]}", `field "relays.0.daily_limit" must be a number (line 2`},
		{"unknown field", `{"from":"noreply@example.org","relays":[{"name":"a","pasword":"` + secret + `"}]}`, `unknown field "pasword"`},
		{"empty", "", "empty or cut off"},
		{"cut off", `{"from":"noreply@example.org","relays":[{"password":"` + secret, "empty or cut off"},
		{"two values", `{"relays":[]} {"relays":[]}`, "more than one JSON value"},
		{"too large", `{"from":"` + strings.Repeat("x", 70<<10) + `"}`, "larger than 64 KiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := mail.ParseConfig(strings.NewReader(tc.in))
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q, want it to contain %q", err, tc.want)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error quotes the secret: %q", err)
			}
		})
	}
}

func TestParseConfigValid(t *testing.T) {
	c, err := mail.ParseConfig(strings.NewReader(`{"from":"noreply@example.org","relays":[{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"k","daily_limit":100}]}`))
	if err != nil || len(c.Relays) != 1 {
		t.Fatalf("relays=%d err=%v", len(c.Relays), err)
	}
}
