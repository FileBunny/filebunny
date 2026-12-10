# Storage adapter: temp.sh

[temp.sh](https://temp.sh) is a free temporary file host without accounts,
run privately; it publishes no terms and names no operator. FileBunny can
keep share links there instead of on its own disk. It only ever stores
ciphertext. Code: `backend/internal/storage/tempsh.go`.

## Only through FileBunny, only for share links

| | temp.sh |
|---|---|
| Route | through FileBunny only: no CORS headers, and the file comes only as the answer to a POST |
| Upload links | no: at most 2 days, too short for an owner who looks later |
| Longest expiry through FileBunny | 2 days (temp.sh keeps every file 3, not adjustable) |
| Delete | **not possible**: the file stays at temp.sh for 3 days after the upload |
| Integrity at upload | none: the reply is only the URL; the size is checked on every download |

As for every adapter, the server sends the ciphertext on, keeps the
metadata and stops handing the file out after the last download, when it
expires or when the sender deletes it; the ciphertext stays at temp.sh
until 3 days after the upload, under a code only this server knows.

## API used

From the [front page](https://temp.sh) (`curl -F "file=@test.txt"
https://temp.sh/upload`) and the download button of a file page (seen
2026-12-10):

| Request | Used for | Expected |
|---|---|---|
| `POST https://temp.sh/upload`, multipart `file` named `data.bin` | upload | `200`, text `https://temp.sh/<code>/data.bin` |
| `POST https://temp.sh/<code>/data.bin`, empty body | download (what the page's button sends) | `200`, `application/octet-stream`; `404` when gone |

A `GET` of the file URL answers with the HTML page; the adapter never
uses it. The code in the reply must be 4 to 16 letters and digits (5 seen)
at exactly `https://temp.sh/<code>/data.bin`, and is checked again before
every download.

## Limits and health

| What | Value | Where |
|---|---|---|
| Longest expiry through FileBunny | 2 days | `Tempsh.MaxExpiry` |
| Size | 100 MiB, FileBunny's limit (temp.sh allows 4 GB) | `FILEBUNNY_MAX_SIZE` |
| Transfers at a time, one transfer, traffic per day | as for every adapter | `remote.go` |
| Health check | every 12 hours, 1 KiB of random bytes; it stays at temp.sh for 3 days | `healthInterval` |
| Taken out of use | after the health check fails, or after 3 failed transfers in a row | `maxFailures` |

## Outgoing requests

Only `https://temp.sh`, port 443, with the checks of every adapter
(`storage/client.go`). Errors never contain the code or a URL.

## What temp.sh can see

This server's IP address, the ciphertext, its size and when it is uploaded
and downloaded. It cannot decrypt anything. The codes are short (5
letters and digits, about 900 million possibilities), so someone who tries
many could find files there; they only get ciphertext.

## Self-hosting

Off by default. Set `FILEBUNNY_TEMPSH=true` (with `deploy/ansible`:
`filebunny_tempsh: true`). No change to `connect-src`. temp.sh is a
private service without terms or uptime promises.

## If temp.sh changes

- `GET /api/v1/storage` shows `available: false`; the log says why.
- `curl -F file=@data.bin https://temp.sh/upload`, then
  `curl -X POST -o out.bin https://temp.sh/<code>/data.bin`.
- `FILEBUNNY_LIVE_STORAGE=tempsh go test -run TestLive ./internal/storage`.
