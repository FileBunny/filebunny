package mail_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FileBunny/filebunny/backend/internal/mail"
)

var mgRelay = mail.Relay{Name: "mg", Type: mail.TypeMailgunAPI, Username: "mg.example.org", Password: "key-secret", DailyLimit: 100, MonthlyLimit: 3000}

func TestMailgunAPIRequest(t *testing.T) {
	s := apiSender(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if r.Method != http.MethodPost || r.URL.Path != "/v3/mg.example.org/messages" || !ok || user != "api" || pass != "key-secret" ||
			r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("request: %s %s auth=%v", r.Method, r.URL.Path, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{
			"from": "FileBunny <noreply@example.org>", "to": "to@example.net", "subject": "Test",
			"text": "line one\n.dot line\n", "o:tracking": "no", "o:tracking-clicks": "no", "o:tracking-opens": "no",
			"h:Auto-Submitted":        "auto-generated",
			"h:List-Unsubscribe":      "<https://example.org/api/v1/mail/block/abc>",
			"h:List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		}
		for k, v := range want {
			if got := r.PostForm.Get(k); got != v {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
		if r.PostForm.Has("html") {
			t.Error("html part sent")
		}
		io.WriteString(w, `{"id":"<20261201.1@mg.example.org>","message":"Queued. Thank you."}`)
	})
	if err := s.Deliver(t.Context(), mgRelay, apiMessage("to@example.net")); err != nil {
		t.Fatal(err)
	}
}

func TestMailgunAPIErrors(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"refused", http.StatusUnauthorized, `{"message":"Forbidden to@example.net"}`, "mailgun-api send failed with code 401"},
		{"no id", http.StatusOK, `{"message":"to@example.net"}`, "mailgun-api response failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := apiSender(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				io.WriteString(w, c.body)
			})
			err := s.Deliver(t.Context(), mgRelay, apiMessage("to@example.net"))
			var se *mail.SendError
			if !errors.As(err, &se) || err.Error() != c.want || se.Permanent() {
				t.Fatalf("error %v", err)
			}
			// Never the response text: it may quote the recipient.
			if strings.Contains(err.Error(), "example.net") {
				t.Error("error quotes the response")
			}
		})
	}
}

func TestMailgunConfig(t *testing.T) {
	load := func(relay string) error {
		p := filepath.Join(t.TempDir(), "smtp.json")
		if err := os.WriteFile(p, []byte(`{"from":"noreply@example.org","relays":[`+relay+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := mail.LoadConfig(p)
		return err
	}
	if err := load(`{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"k","daily_limit":100,"monthly_limit":3000}`); err != nil {
		t.Errorf("valid relay: %v", err)
	}
	for _, bad := range []string{
		`{"name":"mg","type":"mailgun-api","username":"mg.example.org/../x","password":"k","daily_limit":1}`,
		`{"name":"mg","type":"mailgun-api","username":"","password":"k","daily_limit":1}`,
		`{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"","daily_limit":1}`,
		`{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"k","daily_limit":1,"host":"x"}`,
		`{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"k","daily_limit":1,"delete_contacts":true}`,
		`{"name":"mg","type":"mailgun-api","username":"mg.example.org","password":"k","daily_limit":1,"monthly_limit":-1}`,
	} {
		if err := load(bad); err == nil {
			t.Errorf("accepted %s", bad)
		} else if strings.Contains(err.Error(), `"k"`) {
			t.Errorf("error shows the key: %v", err)
		}
	}
}
