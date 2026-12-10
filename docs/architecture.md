# Architecture

## Overview

```mermaid
flowchart LR
    B[Browser<br/>OpenPGP.js] -- "HTTPS: ciphertext only" --> C[Caddy<br/>TLS, CSP, static files]
    C -- "/api/* without client address" --> G[Go backend]
    G --> D[(SQLite<br/>metadata)]
    G --> F[(Disk<br/>ciphertext blobs)]
    B -- "key lookup by e-mail" --> K[Public keyserver]
    G -. "WKD, only when asked" .-> W[Recipient's domain]
    G -. "external storage, when chosen" .-> X[External storage]
    B -. "direct to the service, when chosen" .-> X
```

| Component | Role |
|---|---|
| Browser | Encrypts and decrypts with OpenPGP.js (phase 2). Passwords and private keys never leave it |
| Caddy | TLS, security headers, serves the frontend and `/.well-known/security.txt`, proxies `/api/*`. No access log; forwarding headers stripped; the visitor's address goes to the backend only in `X-FileBunny-Client`, to be hashed |
| Go backend | Stores and serves ciphertext by random ID, enforces limits, removes expired files; optional WKD proxy (phase 3) |
| SQLite | One row per file: ID, hash of the delete token, size, created, expires, download limit and count |
| Disk | One file per upload in `data/blobs/<id>`, written via `data/tmp/` and an atomic rename |
| External storage | Optional (phase 5): ciphertext at an external service instead of on disk, through the server or directly from the browser; see [External storage](#external-storage) |

## Encryption

All encryption happens in the browser with OpenPGP.js
(`frontend/src/lib/crypto.ts`). The output must open with GnuPG 2.4, which
does not support RFC 9580 (v6 packets, SEIPDv2/AEAD), so:

| Choice | Value | Why |
|---|---|---|
| Encryption packet | SEIPDv1 with MDC (`aeadProtect: false`) | Readable by every gpg version |
| Cipher | AES-256 | |
| Password S2K | Iterated and salted (no Argon2) | gpg 2.4 compatible |
| Compression | None | No compression oracle, simpler |
| Literal data | Text: format `u`, no file name. File: format `b` with the file name. Date always 0 | The name is encrypted, the server never sees it; no timestamp leaks |
| Recipient key IDs | Hidden (wildcard, like `gpg --throw-keyids`) | The server cannot link a message to a key on a keyserver |

Files are encrypted as a stream, so memory use does not grow with the file
size. Decryption checks the MDC over the whole message before anything is
shown, so the browser holds the ciphertext and plaintext of one file in
memory (fine at 100 MiB). A message without a file name is shown as text,
as with `echo … | gpg --encrypt`. Decrypted text is never rendered as HTML;
decrypted file names are stripped of directories and control characters.

`frontend/tests/gpg.test.ts` checks both directions against `gpg` with
the test keys in `testdata/keys` (CI requires gpg).

### Algorithms

OpenPGP.js 6 with its defaults, except the encryption settings above.

| | Behavior | Risk and choice |
|---|---|---|
| Our messages | AES-256, SEIPDv1 + MDC, no AEAD | MDC (SHA-1 based) is still sound for integrity; AEAD needs RFC 9580, which gpg 2.4 cannot read. Decryption is all or nothing (`allowUnauthenticatedStream: false`), so no partial plaintext is shown |
| Passwords | Iterated, salted S2K (about 65 MB of hashing per guess) | Anyone with the link can guess offline; Argon2 needs v6 messages. The page warns about passwords under 12 characters; Generate gives 100 bits |
| Recipients' cipher preferences | Fall back to AES-128, never to an old cipher | — |
| Keys we encrypt to | RSA under 2048 bits, DSA, ElGamal and secp256k1 are refused; the page says why and suggests a newer key | — |
| Generated keys | Curve25519 (v4), passphrase required | gpg compatible |
| Messages without integrity protection (SED) | Refused (`allowUnauthenticatedMessages: false`) | Prevents downgrade and EFAIL-style attacks |
| Old ciphers when decrypting (CAST5, 3DES, Blowfish, Twofish) | Accepted, for messages made elsewhere | FileBunny never makes them; their weakness matters only at very large volumes |
| Quantum computers | Public-key encryption (RSA, Curve25519) could be broken by a large quantum computer; AES-256 holds | No post-quantum OpenPGP that gpg reads yet (OpenPGP.js 6.3.2 has no ML-KEM). TLS to the server already uses X25519MLKEM768 |

A future option, not built: an RFC 9580 mode (AEAD, Argon2) for
recipients who use OpenPGP.js or Sequoia instead of gpg 2.4.

## Frontend

Svelte without a router library. Routes live in the URL fragment
(`#/d/<id>/<sha256>`, `#/delete/<id>/<token>`), so the same links work on the site
and in the single HTML file opened from `file://`, and the fragment (with
the delete token) is never sent to the server. The app is built as one
script and one stylesheet, without lazy-loaded chunks or workers, so
`make single` can inline everything into one file with a CSP by hash.

- **Send:** encrypt the stream, upload in one request if the ciphertext
  fits in one chunk (8 MiB), otherwise as a chunked upload with retries.
- **Download:** `HEAD` first, so opening the link (or a link preview bot)
  does not use up a download. After the user clicks, the ciphertext is
  downloaded once and kept in the page, so a wrong password can be retried.
  Text is shown as text, files are offered with `<a download>` from a
  `blob:` URL of type `application/octet-stream`.
- **Send in steps** (`Step.svelte`): only the current step is open, with
  "Step n of 3", a small bar, Back and Next; earlier steps show a summary
  and Change; later steps are not shown. Step 3 (storage, expiry,
  downloads) has defaults and the submit button, so everyone sees them.
  Enter means Next until the last step. Hidden steps keep their fields.
- **Photos** (`CameraCapture.svelte`, `lib/camera.ts`): a third choice
  next to Text and File, on the send page and on upload links. The camera
  starts only on a click (`getUserMedia`, video only). While it is on:
  three resolutions (Small 1280×720, Medium 1920×1080, Largest: what the
  camera gives), Take photo, Flip and Stop on one line. Flip switches
  between front and back on a phone (`facingMode` exact, so the browser
  picks the main lens of that side instead of going through every lens);
  on a computer, whose cameras report no side, it goes to the next webcam.
  If there is no camera on the other side, the current one stays on and
  Flip disappears. Taking the photo stops the camera; Retake starts it
  again. The frame is drawn on a `<canvas>` and
  encoded as JPEG there, so the file has no EXIF (no location, device or
  time); it is encrypted as a file named `photo-<5 random digits>.jpg` (so a
  second photo does not overwrite the first in the recipient's downloads),
  like any other file.
  The photo is only kept in memory: no object URL, no browser storage. The
  camera stops and the canvas and Blob are dropped after sending, on
  Retake, when another choice is picked, when the page is left and on
  `pagehide` (also when the page goes into the back/forward cache). Caddy
  sends `Permissions-Policy: camera=(self)` (and `microphone=(self)` for
  audio, below); location stays off. In the single HTML file the camera
  works where the browser treats `file://` as a secure context.
- **Audio** (`AudioCapture.svelte`, `lib/audio.ts`): a fourth choice,
  on the send page and on upload links. The microphone starts only on a
  click (`getUserMedia`, audio only, one channel) and records with
  `MediaRecorder` at 48 kbit/s, at most 3 minutes (about 1 MB); at the
  limit it stops by itself. The format is the first the browser can
  record: Ogg/Opus (Firefox), WebM/Opus (Chrome) or MP4/AAC (Safari),
  encrypted as `audio-<5 random digits>.ogg|webm|m4a`. A timer and a
  level meter (Web Audio `AnalyserNode`) show that it records; while it
  records, sending asks to stop first. Play decodes the recording with
  the Web Audio API (`decodeAudioData`), so there is no object URL and no
  `media-src` in the CSP; the decoded sound (about 35 MB for 3 minutes)
  is dropped when playing ends. Chunks come every second, so a microphone
  that goes away keeps what was recorded. As for photos: only in memory,
  dropped after sending, on Record again, on another choice, when the
  page is left and on `pagehide`. Caddy sends
  `Permissions-Policy: microphone=(self)`. WebM from Chrome has no
  duration in its header (VLC and mpv play it; some players cannot seek),
  and the recorder writes its name in the file (`Chrome`, or
  `ENCODER=Mozilla<version>` in Firefox's Ogg tags), inside the
  encryption.
- **Fingerprints as QR codes** (`OPENPGP4FPR:<fingerprint>`, readable by
  OpenPGP apps such as OpenKeychain), drawn as one SVG path from
  `qrcode-generator` (MIT, no dependencies, pinned): no HTML strings,
  nothing loaded.
- **Look:** one stylesheet with color tokens, a light and a dark version
  that follow the system setting (`prefers-color-scheme`), system fonts
  only. The logo is an inline SVG component, and the favicon is the same
  SVG as a `data:` URI in `index.html`, so the single HTML file needs no
  extra asset and the CSP stays `style-src 'self'`, `img-src 'self' data:`.

Runtime dependencies: `openpgp` and `qrcode-generator`, both pinned.

## Public keys

In public-key mode the send page shows the chosen recipients in a frame
on top, and below it two tabs to add a key; once there is a recipient
the tabs fold away behind "Change key" and "Add another recipient".
Background information sits behind small ⓘ toggles (`<details>`, no
script). There are three ways to get a recipient's key
(`frontend/src/components/KeyPicker.svelte`,
`frontend/src/lib/keylookup.ts`):

1. **From your device:** choose a file (`.asc`, `.gpg`, `.pgp`, `.key`),
   drop it on the key field, or paste it. The key is read in the browser
   only and never sent anywhere.
2. **Look up by e-mail:** only when the user clicks "Look up key", the
   browser asks a public keyserver over its VKS API
   (`GET /vks/v1/by-email/<address>`; the host is set in
   `frontend/src/lib/keylookup.ts`). It uses a keyserver that only
   publishes user IDs whose address it has verified.
3. **Also via WKD** (checkbox, off by default; hidden when the server has
   `FILEBUNNY_WKD_PROXY=false`): the backend fetches the key from the
   recipient's own domain (`POST /api/v1/wkd`, see `docs/api.md`). A
   browser cannot do this itself: the domains are arbitrary and cannot be
   listed in the CSP.

Enabled sources run in parallel, each with a 10 s timeout and a 1 MiB
cap, without cookies, referrer, cache or redirects. Every key is parsed
by OpenPGP.js in the browser; only keys with a valid (not revoked) user ID
for exactly the looked-up address that can encrypt are offered, and the
page lists what was dropped and why. Results are merged by fingerprint.
If the sources return different keys, or one source returns several, the
page shows a warning; it never picks a key itself. The user clicks "Use
this key"; every recipient shows its fingerprint (with a copy button) and
source.

**Recipients:** a new key (from a file, a drop, a paste or "Use this
key") replaces the current recipient, and the page says which one it
replaced, so a key added by mistake cannot silently stay: every key on
the list can open the message. Several recipients are still possible
through "Add another recipient"; the page then states that each of them
can open the one message with their own private key (one session key,
encrypted to every recipient, as `gpg -r a -r b`). A pasted key is read
as soon as the armored block is complete.

**Optional WKD check:** for any key on the recipient list (also one from
the device or a keyserver), "Check with the recipient's domain (WKD)"
fetches the WKD key for every address in its user IDs and compares
fingerprints: *matches*, *different key published* (warning), *no WKD key
published* (neutral: most domains publish none) or *check failed*. It is
never needed to send and never runs automatically.

Keyservers that accept any key for any address are deliberately not
used. Neither are keyservers without CORS headers on "not found": a
browser cannot tell a missing key from an outage, and proxying them would
show our server every looked-up address.

**Who sees what:**

| Way | Sees the looked-up address | Sees your IP address |
|---|---|---|
| From your device | Nobody | Nobody |
| Keyserver | The keyserver | The keyserver |
| WKD (lookup or check) | FileBunny's server (never logged or stored) and the recipient's domain | Only FileBunny's server; the recipient's domain sees the server's address |

**CSP:** `connect-src` is `'self'` plus exactly the keyserver's host and,
for the direct route to external storage, the hosts of those adapters (in
`deploy/Caddyfile` and in the single HTML's CSP); no wildcard.

## Upload links

An upload link lets anyone send something that only its owner can open
(`frontend/src/pages/Receive.svelte`, `InboxUpload.svelte`,
`InboxManage.svelte`; `backend/internal/server/inbox.go`).

1. **The owner** picks a public key: a new key pair generated in the
   browser (see below) or an existing key (from the device or looked
   up). The browser sends the armored public key to
   `POST /api/v1/inboxes` and gets an ID and a management token. The
   page shows two links:
   - the **upload link** `#/u/<id>/<fingerprint>`, to give to senders;
   - the **management link** `#/m/<id>/<token>`, to keep.
2. **A sender** opens the upload link. The page fetches the key
   (`GET /api/v1/inboxes/{id}`) and **checks that its fingerprint equals
   the one in the link**; otherwise it refuses to send anything. So a
   server or database that swapped the key is caught, as long as the
   link reached the sender intact. Then it encrypts in the browser and
   uploads, in one request or chunked. The sender gets no ID or token.
3. **The owner** opens the management link: lists what arrived, unlocks
   the private key once in the page (never uploaded), opens items (text
   as text, files as downloads), saves them encrypted for gpg, deletes
   them, or revokes the link (stops uploads, deletes everything).

Files of a link are only served with the management token; the public
`/api/v1/files/{id}` routes never return them. Limits per link: uploads
(1–100, default 10), 100 MiB in total, open 1 day to 30 days (default
7); each file is kept 7 days after it arrived, also when the link closes
earlier. Counters are updated in the same transaction as the file row.

**Key pairs** (`#/key`, and inside the Receive page) are generated with
OpenPGP.js as Curve25519 in the v4 "legacy" format (EdDSA + ECDH): gpg
2.4 cannot import the RFC 9580 keys OpenPGP.js makes by default. The
private key always gets a passphrase, and the page only lets the user
go on after saving it (as an `.asc` file from a `blob:` URL) and
confirming. Name and e-mail are optional; without both the user ID is
"FileBunny key". With an e-mail address the public key can be published
on the keyserver (VKS API, directly from the browser), which then mails a
verification link.

## External storage

A share link's ciphertext can be kept at an external service instead of
on this server's disk (`backend/internal/storage`, step 3 on Send). There are
several external adapters, each with its own page in
[`docs/storage/`](storage/). The owner of an upload
link can choose external storage too, through FileBunny only and only
at adapters that allow it (`upload_links` in `GET /api/v1/storage`;
only where files are kept for 6 days or more) (`inboxes.storage`): uploads to the link are sent on like share links, and
the owner's downloads are streamed back. The sender of a share link
chooses:

- **On FileBunny** (default).
- **Through FileBunny:** the server receives the ciphertext as usual
  (single or chunked), sends it on with its SHA-256 and drops its local
  copy. The share link carries the SHA-256 the sender's browser took of
  the ciphertext; the recipient's browser decrypts nothing that does not
  match (for upload links the owner's browser checks against the sum the
  server kept), so a service cannot hand over another message. Downloads are fetched from the service and streamed; download
  limit, expiry and delete link work as for local files. The service sees
  only this server. The blob is named by a server-generated random
  reference, or by the name the service returns (most adapters), checked against a
  strict pattern; nothing from the client goes into a URL. When the file is
  deleted, expires or has its last download, the reference moves to a
  `remote_trash` table in the same transaction and is deleted at the
  service in the background (after the last download: right after the
  transfer, otherwise after an hour of grace for a running transfer),
  retried until it succeeds. A service that cannot delete (all but
  Filebin) keeps the ciphertext until its own expiry, one of them
  permanently; FileBunny no longer hands it out, and every page that
  chooses such a service or deletes says so. A service with an hourly
  upload limit gets at most that many uploads from this server.
- **Directly:** the browser uploads to the service itself; the server
  knows nothing about the file. The link is `#/x/<adapter>/<reference>/<sha256>`, with the
  service's reference and the SHA-256 of the ciphertext only in the fragment; nothing that does not
  match is decrypted, because anyone with the reference may be able to replace the file. No download limit or delete
  link; the service's own expiry applies, and it sees the sender's and
  recipients' IP addresses. If the browser cannot fetch the file (the
  service wants to check the browser first), the page sends the recipient
  to the service in a new tab and decrypts the saved file.

Each service gets a health check every 12 hours (a random 1 KiB blob:
upload, download, compare, delete) and is taken out of use after 3 failed
transfers in a row. While out of use, uploads there are refused with `503`
before any data is sent. Transfers are capped at 8 at a time per service,
15 minutes each, and a daily traffic cap for the whole server
(`FILEBUNNY_PROXY_DAILY_BYTES`). `GET /api/v1/storage` and `#/status` show
the state. Outgoing requests use their own client with the same address
checks as WKD, fixed hosts and at most one redirect between them.

## E-mail

The sender of a share link can have the link mailed
(`backend/internal/mail`, `internal/server/mail.go`,
`MailLink.svelte`). The browser sends the address with the delete token
to `POST /api/v1/files/{id}/notify`; the server builds a fixed English
text with the link and sends it through one of the configured SMTP
relays. Only TLS with verified certificates is used. Nothing from the
client goes into the mail except the recipient address, which is checked
strictly (plain ASCII, no line breaks) and only used as the recipient.

- **Relays:** listed in a secret file (`FILEBUNNY_SMTP_FILE`), each with
  a daily limit; used round-robin, skipping relays that are full or fail.
  A relay that refuses the recipient (5xx) is not retried elsewhere.
- **Relay types:** SMTP (the default), or a relay's HTTPS API for
  servers whose provider blocks outgoing SMTP (`internal/mail/api.go`;
  one page per type in [`docs/mail/`](mail/)). Its address is fixed in
  the code, it follows no redirects and uses no proxy, and every
  message turns tracking off. Both types share the limits and the
  round-robin; other APIs can be added as further types.
- **No address is stored or logged.** The limits and the block list use
  an HMAC of the lower-cased address with a secret key in the data
  directory (`mail-pepper`). Errors carry the SMTP code or HTTP status
  only, since relays echo addresses in their replies. The relay itself
  keeps its own logs, and may keep each recipient as a contact.
- **Contact cleanup** (`internal/server/contacts.go`): for API relays
  with `delete_contacts` (default on), once a day (first a minute after
  the start) the server lists the relay's contacts and deletes those
  older than a day with the relay's GDPR delete, at most 2000 per relay and
  day, one request at a time with a pause, stopping at a rate limit.
  Contacts that unsubscribed at the relay or complained go on the block
  list first, so those requests reach FileBunny. Nothing about the
  addresses is logged, only counts.
- **Blocking:** every mail has a block link (`#/block/<token>`, the token
  being that HMAC) and a one-click `List-Unsubscribe` header. Opening the
  page does nothing until the visitor confirms.
- **Limits:** per link, per address per day, server-wide per day, per
  relay per day, and 4 deliveries at a time.

## Abuse limits

`internal/ratelimit` and `internal/pow`, wired in `server/abuse.go`.

- **Who is a visitor:** Caddy puts the connection's address in
  `X-FileBunny-Client` (a value sent by the client is replaced). The
  backend removes the header and keeps an HMAC of the address (IPv6 by
  /64) with a random key that changes every UTC day and exists only in
  memory. The hashes cannot be turned back into addresses or linked
  across days.
- **Limits:** per visitor per hour and per day, in memory only, for at
  most 200,000 visitors (beyond that `503`). See
  [api.md](api.md#proof-of-work-and-limits).
- **Proof of work:** stateless challenges signed with an in-memory key,
  bound to the action and the visitor, valid 10 minutes, usable once
  (used ones remembered until they expire, at most 200,000). Difficulty
  16 bits (well under a second in a laptop browser, about 3 to 7 s on a
  phone without a JavaScript JIT, such as Vanadium), one bit more per doubling of the visitor's activity this hour.
  The work is split into 16 smaller proofs: the same average, but the
  time varies little, and the page can show real progress.
  The browser solves it with its own SHA-256 (`lib/sha256.ts`), in slices
  on the page.
- Visitors behind one address (a company, mobile carrier, Tor exit)
  share limits; the limits are set for that.
- There is no report button or takedown function for visitors: the
  operator cannot judge encrypted content, and a report that removes a
  file would let anyone break a one-time link. Reports go to the abuse
  address on the contact page; files expire within 7 days. For a report
  or order the operator acts on, `filebunny remove` removes one file or
  upload link on the server itself, and `filebunny info` shows what is
  stored about it (self-hosting.md, "Removing one file").

## Releases and verification

A tag `vX.Y.Z` on `main` runs `.github/workflows/release.yml`: it pushes
multi-arch images to GHCR and publishes the files from
`scripts/release-files.sh` (binaries, the served frontend and a hash per
served file, the single HTML file, `SHA256SUMS`), all with build
provenance attestations signed through Sigstore. The version is a build
input, so builds stay reproducible; `GET /api/v1/version` and the footer
show it. `scripts/verify-site.sh` checks a live site against its release;
`.github/workflows/watch.yml` runs it every hour. See
[verify.md](verify.md) and [release.md](release.md).

## Request flow

**Upload** — `POST /api/v1/files`
1. Check `expires` (1 minute to 7 days), `max_downloads` (1 to 100) and
   `Content-Length` (≤ 100 MiB).
2. Reserve the size against the storage quota (`507` if full).
3. Stream the body to `data/tmp/upload-*`; each read must make progress
   within a minute.
4. `fsync`, generate ID and delete token, insert the row, rename the
   temp file to `data/blobs/<id>`.
5. Return ID, delete token and expiry.

**Chunked upload** — `POST /api/v1/uploads` opens a session (in memory,
max 50 server-wide) with a random ID and an upload token. Each `PUT`
appends one chunk (≤ 16 MiB) at the expected offset to a temp file and
reserves its size against the quota; a failed chunk is truncated away so
it can be retried. `POST …/complete` runs step 4 above. Sessions without a
request for 2 minutes are discarded, with their temp file and quota.

**Download** — `GET /api/v1/files/{id}`: validate the ID format, count the
download in one `UPDATE … RETURNING` that only matches a non-expired row
with downloads left (so concurrent downloads can never exceed the limit),
open the blob and stream it as an attachment. The last allowed download
removes the row and the blob right away; the open handle keeps streaming.
A download counts when it starts, also if the client aborts it. `HEAD`
returns the same headers (expiry, downloads left) without counting.

**Delete** — `DELETE /api/v1/files/{id}` with the delete token: compare the
token's hash in constant time, delete the row, then the blob.

**WKD lookup** — `POST /api/v1/wkd`: validate the address (strict
ASCII, no IP literals or ports), take one of 8 server-wide slots (`503`
if none), then fetch the advanced URL on `openpgpkey.<domain>`, and the
direct URL on `<domain>` only if that host does not exist. The dedicated
HTTP client (`internal/wkd`) speaks HTTPS to port 443 only, uses no proxy,
follows no redirects, verifies TLS, checks every resolved address and
again the address actually connected to (dialer `Control`, against DNS
rebinding) and refuses loopback, private, link-local, CGNAT, multicast,
reserved, documentation and IPv4-in-IPv6 ranges. 10 s and 1 MiB at most.
The key bytes go back unparsed.

**Cleanup** — every minute, delete rows and blobs whose expiry has passed.
At startup, also remove temp files and blobs without a row (left over
after a crash).

## What is stored

| Data | Where | How long |
|---|---|---|
| Ciphertext | `data/blobs/<id>`, or at the external service chosen | Until expiry (max 7 days, or the adapter's own limit) or deletion |
| Storage name and reference at the external service | SQLite (`files`; `remote_trash` until it is deleted there) | Same as the file, plus until the service confirms the deletion |
| ID, size, created, expires, download limit and count | SQLite | Same, or until the last allowed download |
| SHA-256 of the delete token | SQLite | Same |
| SHA-256 of the ciphertext (for the mailed share link and an upload link's file list; the browser checks downloads against it) | SQLite | Same |
| Client IP address | Nowhere. In memory only as a keyed hash (daily random key, never stored) with hourly and daily counters | Until the hour or day ends, or a restart |
| Looked-up e-mail addresses (WKD) | Nowhere; in memory during the request only | — |
| Upload links: the owner's public key (incl. its user IDs), SHA-256 of the management token, expiry, limits and counters | SQLite | Until the link is revoked, or expired and empty |
| Files received by an upload link | `data/blobs/<id>`, row with `inbox_id`; or at the link's external storage, as above | 7 days after arrival (or the adapter's own limit), or until deleted or the link is revoked |
| Private keys and passphrases of generated key pairs | Nowhere (browser only) | — |
| Recipient addresses of mailed links | Nowhere; in memory during the delivery only. The relay sees them | — |
| Mail counters: HMAC of each address, per relay and in total, per day; mails per link | SQLite (`mail_counts`, `files.notified`) | Until the next day's cleanup; with the file |
| Addresses that asked for no mail | SQLite (`mail_blocks`): only the HMAC | Until allowed again |
| Key for the address HMAC | `data/mail-pepper` | Permanent |
| Totals per UTC day: uploads, uploads to upload links, downloads, fetches by link owners | SQLite (`daily_counts`): one row per day, nothing per file, visitor or time of day; read by the operator's monitoring (`deploy/ansible`) | 400 days, then added up per month in `monthly_counts` (kept) |
| File name, content type, plaintext | Nowhere (encrypted inside the ciphertext from phase 2) | — |
| Photos taken with the camera | Nowhere before encryption: in the page's memory only, dropped after sending or when the page is left | — |
| Audio recorded with the microphone | The same as photos | — |
| Logs | Container stdout | No IPs, no IDs, no tokens; see below |

### Logs

- **Backend:** startup, shutdown, cleanup counts and server-side errors. Every
  message passes through `internal/logging`, which redacts anything that
  looks like an IP address. Handlers never log the client address, file
  IDs or tokens.
- **Caddy:** no access log. The error log (level `WARN`) has the client IP,
  headers and URI removed by a filter.
- `scripts/smoke-test.sh` checks both in CI.

## Threat model

### What FileBunny protects against

- **A curious or compromised server** reading your files: it only stores
  ciphertext. Without the password or private key it learns nothing about
  the content, file name or type (from phase 2).
- **Link leaks** revealing content: links never contain passwords or keys.
- **Server-side tracking** of who uploads or downloads: no IP addresses,
  no cookies, no trackers, no external scripts.

### What it does not protect against

- **Malicious JavaScript served by the server.** If filebunny.eu were
  compromised and served altered code, that code could read what you type.
  Mitigations: reproducible builds, signed releases, an hourly external
  watcher and a downloadable single HTML file; see
  [verify.md](verify.md).
- **Weak passwords.** In password mode, anyone with the link can try to
  guess the password offline.
- **Metadata visible to the server:** ciphertext size, upload and download
  times. Your IP address is visible to your network and to the hosting
  provider's infrastructure, even though FileBunny does not store it.
- **Compromised devices** of sender or recipient.
- **A wrong public key.** A keyserver or a domain can serve a key that is
  not the recipient's (some keyservers accept any key for any address; the
  one FileBunny uses verifies the address, not the person; a domain can
  be compromised). The page warns when sources
  disagree and offers a WKD check, but only comparing the fingerprint with
  the recipient through another channel proves the key is theirs.
- **A swapped key behind an upload link** if the link itself was
  changed on its way to the sender: the fingerprint check only proves
  that the server sends the key the link names. Send upload links
  through a channel you trust.
- **The server knows whose upload link it is** when the key's user IDs
  contain a name or e-mail address. A generated key without them avoids that.
- **Lookups revealing who you write to.** The keyserver sees your IP
  address and the e-mail address you look up; with WKD on, FileBunny's
  server sees the e-mail address (not stored). Loading the key from your device avoids
  both.
- **External storage** you chose: the service can delete the file at any
  time, and with the direct route it sees your IP address and so does
  anyone who learns the link's reference; that person can also delete it.
  It can never decrypt it.
- **A mailed link looking like phishing.** The mail has no sender name
  (that would be free text from the client); recipients only know it is
  real if the sender told them. Its fixed text never asks for a password.
- **Someone you gave the link to** sharing it further. Use public-key mode
  if only a specific person may read it.

## Limits and abuse

| Limit | Default | Setting |
|---|---|---|
| Max upload | 100 MiB (ciphertext) | `FILEBUNNY_MAX_SIZE` |
| Total storage | 20 GiB | `FILEBUNNY_MAX_TOTAL_SIZE` |
| Expiry | 24 h default, 1 min – 7 days | `FILEBUNNY_DEFAULT_EXPIRY`, `FILEBUNNY_MAX_EXPIRY` |
| Stalled transfer | 1 minute without progress | fixed |
| Open upload links | 1000 server-wide | `FILEBUNNY_MAX_INBOXES` |
| Per upload link | 10 uploads (max 100), 100 MiB, open 7 days (max 30) | `FILEBUNNY_INBOX_*` |
| WKD lookups in progress | 8 server-wide, 10 s and 1 MiB each | fixed; switch off with `FILEBUNNY_WKD_PROXY` |
| External storage | 8 transfers per service, 15 min each; 50 GiB of traffic per UTC day | fixed; `FILEBUNNY_PROXY_DAILY_BYTES`; off unless an adapter is switched on |
| E-mail | 3 addresses per link, 3 mails per address per day, 500 per day, each relay's own daily limit, 4 at a time, 30 s each | `FILEBUNNY_MAIL_*`, `daily_limit` per relay; off without relays |

| Per visitor | 60 uploads, 1 GiB, 10 upload links, 10 mails, 60 WKD lookups, 600 downloads per hour; more per day (see api.md) | fixed; `FILEBUNNY_RATE_LIMITS` |
| Proof of work | 16 bits, +1 per doubling of activity, max 28 | `FILEBUNNY_POW_BITS` |

## Code layout

See [CLAUDE.md](../CLAUDE.md#layout).
