package mail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// TypeMailgunAPI is Mailgun's messages API over HTTPS, in the EU region.
// Username is the sending domain registered at Mailgun (for example
// filebunny.eu or mg.filebunny.eu), password the API key; host and port
// are fixed (mailgunBase).
const TypeMailgunAPI = "mailgun-api"

// mailgunBase is the only host the Mailgun relay ever connects to: the EU
// region, so mail and its logs stay in the EU.
const mailgunBase = "https://api.eu.mailgun.net"

// sendMailgun posts m to Mailgun's messages API. Errors hold the HTTP
// status only, never the response, which may quote the recipient.
func (s Sender) sendMailgun(ctx context.Context, r Relay, m Message) error {
	ctx, cancel := context.WithTimeout(ctx, s.apiTimeout())
	defer cancel()

	form := url.Values{
		"from":    {"FileBunny <" + m.From + ">"},
		"to":      {m.To},
		"subject": {m.Subject},
		"text":    {m.Body},
		// No tracking: no rewritten links, no pixel, whatever the
		// account's setting.
		"o:tracking":        {"no"},
		"o:tracking-clicks": {"no"},
		"o:tracking-opens":  {"no"},
		"h:Auto-Submitted":  {"auto-generated"},
	}
	if m.Unsubscribe != "" {
		form.Set("h:List-Unsubscribe", "<"+m.Unsubscribe+">")
		form.Set("h:List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	// The domain is checked in LoadConfig (a host name), so it cannot
	// change the path.
	endpoint := s.base(mailgunBase) + "/v3/" + url.PathEscape(r.Username) + "/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return &SendError{Via: TypeMailgunAPI, Step: "request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("api", r.Password)

	resp, err := s.apiClient().Do(req)
	if err != nil {
		return &SendError{Via: TypeMailgunAPI, Step: "connect"}
	}
	defer resp.Body.Close()
	var result struct {
		ID string `json:"id"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponse)).Decode(&result)
	if resp.StatusCode != http.StatusOK {
		return &SendError{Via: TypeMailgunAPI, Step: "send", Code: resp.StatusCode}
	}
	if decodeErr != nil || result.ID == "" {
		return &SendError{Via: TypeMailgunAPI, Step: "response"}
	}
	return nil
}
