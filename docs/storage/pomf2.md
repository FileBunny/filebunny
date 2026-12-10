# Storage adapter: pomf2.lain.la

[pomf2.lain.la](https://pomf2.lain.la) is a Pomf clone run by one person
(lain.la, US law), without accounts. **It keeps every file permanently and
cannot delete one.** FileBunny can keep share links and upload links
there. It only ever stores ciphertext. Code:
`backend/internal/storage/pomf2.go`.

## Permanent storage

The FAQ says: "All files are kept permanently". FileBunny still enforces
its own expiry, download limit and delete link, so the share link stops
working as usual, but the ciphertext stays at pomf2.lain.la for good,
under a name only this server knows. The send and upload link pages say so
as a warning; the label in the choice says "keeps files permanently".

Why that matters: a copy that never goes away can be attacked for as long
as anyone likes. With a public key that needs the private key. With a
**password**, whoever gets the copy (the operator, someone who finds the
name, or anyone after a leak) can keep guessing it offline. Use a long
password or a public key with this adapter.

## Only through FileBunny

| | pomf2.lain.la |
|---|---|
| Route | through FileBunny only: no CORS headers |
| Upload links | yes |
| Longest expiry through FileBunny | `FILEBUNNY_MAX_EXPIRY` (7 days by default) |
| Delete | **not possible, ever** |
| Integrity at upload | the reply must report the uploaded size |

## API used

The Pomf API (as in [Pomf Tools](https://pomf2.lain.la/tools.html)), seen
2026-12-10:

| Request | Used for | Expected |
|---|---|---|
| `POST https://pomf2.lain.la/upload.php`, multipart `files[]` named `data.bin` | upload | `200`, JSON `{"success": true, "files": [{"url": "https://pomf2.lain.la/f/<name>.bin", "size": <n>, ...}]}` |
| `GET https://pomf2.lain.la/f/<name>.bin` | download | `200`, `application/octet-stream`; `404` when gone |

The name must be 6 to 16 letters and digits (8 seen) at exactly
`https://pomf2.lain.la/f/<name>.bin`; checked again before every download.

**User-Agent:** the service answers `403` to Go's default User-Agent
(`Go-http-client/2.0`) and to an empty one (seen 2026-12-10). This adapter
alone sends `pomf-client/1.0`: it names the protocol, and neither claims
to be a browser or another tool nor names FileBunny. Every other adapter
sends Go's default.

## Limits and health

| What | Value | Where |
|---|---|---|
| Longest expiry through FileBunny | `FILEBUNNY_MAX_EXPIRY` | `Pomf2.MaxExpiry` (365 days, capped by the server) |
| Size | 100 MiB, FileBunny's limit (the service allows 1 GiB) | `FILEBUNNY_MAX_SIZE` |
| Transfers at a time, one transfer, traffic per day | as for every adapter | `remote.go` |
| Health check | every 12 hours, 1 KiB of random bytes, **kept there for good**: two files a day | `healthInterval` |
| Taken out of use | after the health check fails, or after 3 failed transfers in a row | `maxFailures` |

## Outgoing requests

Only `https://pomf2.lain.la`, port 443, with the checks of every adapter
(`storage/client.go`). Errors never contain the name or a URL.

## What pomf2.lain.la can see

This server's IP address, the ciphertext, its size and when it is uploaded
and downloaded. Its FAQ says files can be audited automatically or by hand
and that all files are public by their name. It cannot decrypt anything.

## Self-hosting

Off by default. Set `FILEBUNNY_POMF2=true` (with `deploy/ansible`:
`filebunny_pomf2: true`). No change to `connect-src`. Read the
[FAQ](https://pomf.lain.la/f/faq.html) and the privacy policy
(`https://lain.la/privacy.txt`) first, and decide whether permanent
storage of ciphertext fits your users.

## If pomf2.lain.la changes

- `GET /api/v1/storage` shows `available: false`; the log says why.
- `FILEBUNNY_LIVE_STORAGE=pomf2 go test -run TestLive ./internal/storage`
  (the test file stays there for good).
