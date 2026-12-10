# Storage adapter: tmpfiles.org

[tmpfiles.org](https://tmpfiles.org) is a free temporary file host without
accounts; its operator is not named (contact: info@tmpfiles.org). FileBunny
can keep share links there instead of on its own disk. It only ever stores
ciphertext: encryption happens in the browser, as for local storage. Code:
`backend/internal/storage/tmpfiles.go`.

## Only through FileBunny, only for share links

| | tmpfiles.org |
|---|---|
| Route | through FileBunny only: the file page and the file send no CORS headers (only the upload API does), so a browser on another site cannot fetch them |
| Upload links | no: at most 47 hours, too short for an owner who looks later |
| Longest expiry through FileBunny | 47 hours (tmpfiles.org keeps the file 48) |
| Delete | **not possible**: the file stays at tmpfiles.org for 48 hours after the upload |
| Integrity at upload | none: the reply has no size or checksum; the size is checked on every download |

**Through FileBunny**, the server receives the ciphertext as for local
storage, sends it on and deletes its local copy. tmpfiles.org only sees
this server. FileBunny keeps the metadata (expiry, downloads left, hash of
the delete token) and stops handing the file out after the last download,
when it expires or when the sender deletes it. The ciphertext itself stays
at tmpfiles.org until 48 hours after the upload. Only this server knows
its ID.

## API used

From [tmpfiles.org/api](https://tmpfiles.org/api), and for the download the
file page as a browser shows it (seen 2026-12-10):

| Request | Used for | Expected |
|---|---|---|
| `POST https://tmpfiles.org/api/v1/upload`, multipart `expire=172800` and `file` named `data.bin` | upload | `200`, JSON `{"status": "success", "data": {"url": "https://tmpfiles.org/<id>/data.bin"}}` |
| `GET https://tmpfiles.org/<id>/data.bin` | file page | `200` HTML with a signed link `https://tmpfiles.org/dl/<unix time>.<signature>/<id>/data.bin`; `404` when the file is gone |
| `GET https://tmpfiles.org/dl/<time>.<signature>/<id>/data.bin` | download | `200`, `application/octet-stream` |

- `expire` is always the maximum (48 hours); FileBunny's own expiry is
  shorter and enforced by FileBunny.
- The name must be long enough: `t.txt` gets `422 Invalid file name`;
  `data.bin` works. The original file name never reaches tmpfiles.org.
- The ID in the reply must be 6 to 32 letters and digits at exactly
  `https://tmpfiles.org/<id>/data.bin` (no port, user, query or fragment).
  It is checked again before every download.
- From the page only the signed link for this very ID is used, matched by
  a strict pattern (digits, a dot, hex), and the download URL is built
  from it on tmpfiles.org itself. Without the signature, `/dl/...`
  redirects to the page. The page is read up to 64 KiB.

## Limits and health

| What | Value | Where |
|---|---|---|
| Longest expiry through FileBunny | 47 hours | `Tmpfiles.MaxExpiry` |
| Size | 100 MiB, FileBunny's limit and tmpfiles.org's | `FILEBUNNY_MAX_SIZE` |
| Uploads per hour | 100, server-wide (its terms: 200 per user, and this server is one user); more get `503` with `Retry-After` | `Tmpfiles.MaxUploadsPerHour` |
| Transfers at a time, one transfer, traffic per day | as for every adapter: 8, 15 minutes, `FILEBUNNY_PROXY_DAILY_BYTES` | `remote.go` |
| Health check | every 12 hours, 1 KiB of random bytes; it stays at tmpfiles.org for 48 hours | `healthInterval` |
| Taken out of use | after the health check fails, or after 3 failed transfers in a row | `maxFailures` |

## Outgoing requests

Only `https://tmpfiles.org`, port 443, with the checks of every adapter
(`storage/client.go`): public addresses only, checked at dial time; at
most one redirect, over https to the same host; no proxy; limited header
and reply sizes; time limits. Errors never contain the ID or a URL.

## What tmpfiles.org can see

This server's IP address, the ciphertext, its size and when it is uploaded
and downloaded. tmpfiles.org cannot decrypt anything. Anyone who learns the
ID could fetch the ciphertext until it expires; the ID is random (12
letters and digits seen) and only this server knows it.

## Self-hosting

Off by default. Set `FILEBUNNY_TMPFILES=true` (with `deploy/ansible`:
`filebunny_tmpfiles: true`). No change to `connect-src`. Read the
[terms](https://tmpfiles.org/tos) before you offer it: 100 MiB, 200
uploads an hour, at most 48 hours, no "commercial automation without
permission".

## If tmpfiles.org changes

- `GET /api/v1/storage` shows `available: false`; the log says why
  (`external storage check failed`, e.g. "no download link on the file
  page").
- Check the upload reply and the page:
  `curl -F expire=3600 -F file=@data.bin https://tmpfiles.org/api/v1/upload`,
  then `curl -s https://tmpfiles.org/<id>/data.bin | grep /dl/`.
- `FILEBUNNY_LIVE_STORAGE=tmpfiles go test -run TestLive ./internal/storage`
  runs the same round trip from a laptop.
