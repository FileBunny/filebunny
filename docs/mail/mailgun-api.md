# Mail relay type: `mailgun-api`

Like [`mailjet-api`](mailjet-api.md), for servers whose provider blocks
outgoing SMTP: the backend sends through [Mailgun](https://www.mailgun.com)'s
messages API over HTTPS in the **EU region** (`api.eu.mailgun.net`), so
only port 443 is needed. Code: `backend/internal/mail/mailgun.go`. The
general relay setup (the secret file, limits, DNS) is in
[self-hosting.md](../self-hosting.md#e-mail).

## Configuration

The relay takes no `host`, `port`, `implicit_tls` or `delete_contacts`;
`username` is the sending domain as registered at Mailgun (EU region),
`password` a sending API key:

```json
{"name": "mailgun", "type": "mailgun-api",
 "username": "filebunny.eu", "password": "<API key>",
 "daily_limit": 100, "monthly_limit": 3000}
```

`monthly_limit` (any relay type, optional) stops the relay for the rest
of the UTC calendar month once it is reached; the next relay takes over,
as with `daily_limit`. Set both to the plan's limits.

## How it sends

- One fixed host, `https://api.eu.mailgun.net`, path
  `/v3/<domain>/messages`; the domain comes from the configuration and is
  checked to be a plain host name. Nothing from the client goes into the
  request but the checked recipient.
- Basic auth `api:<key>`, form-encoded: `from`, `to`, `subject`, `text`
  (no HTML), `h:Auto-Submitted`, `h:List-Unsubscribe` and
  `h:List-Unsubscribe-Post`, and tracking off (`o:tracking`,
  `o:tracking-clicks`, `o:tracking-opens` = `no`).
- No redirects, no proxy from the environment, TLS 1.2+ with a verified
  certificate; the response is capped and only its status kept (it may
  quote the recipient). An API error never counts as a refused recipient.

## At Mailgun

- Add the domain in the **EU** region and set the DNS records Mailgun
  shows (SPF `include:mailgun.org` in the same SPF record as other
  relays, DKIM). Turn off open and click tracking for the domain as well.
- Mailgun keeps event logs (with recipient addresses) for a time that
  depends on the plan; there is no contact list to clean up as at
  Mailjet. Check the retention in the account and mention it in the
  privacy statement if it differs from the other relay.
- Use a sending API key for the domain, not the account's main key.
