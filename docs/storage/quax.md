# Storage adapter: qu.ax

[qu.ax](https://qu.ax) is a free file host without accounts that offers
upload tools (curl, ShareX). FileBunny can keep share links and upload
links there instead of on its own disk. It only ever stores ciphertext.
Code: `backend/internal/storage/quax.go`.

## Only through FileBunny

| | qu.ax |
|---|---|
| Route | through FileBunny only: no CORS headers, and the file is only served with a Referer from qu.ax (hotlink protection), which a browser on another site cannot send |
| Upload links | yes: files are kept for 7 days |
| Longest expiry through FileBunny | 6 days (FileBunny asks qu.ax for 7) |
| Delete | **not possible**: the file stays at qu.ax for 7 days after the upload |
| Integrity at upload | the reply must report the uploaded size |

As for every adapter, the server sends the ciphertext on, keeps the
metadata and stops handing the file out after the last download, when it
expires or when it is deleted; the ciphertext stays at qu.ax until 7 days
after the upload, under a name only this server knows.

## API used

From [qu.ax/tos](https://qu.ax/tos) ("Quick Upload Guide") and the file
page's download link (seen 2026-12-10):

| Request | Used for | Expected |
|---|---|---|
| `POST https://qu.ax/upload`, multipart `expiry=7` and `files[]` named `data.7z` | upload | `200`, JSON `{"success": true, "files": [{"url": "https://qu.ax/<name>", "size": <n>, "duplicate": false, ...}]}` |
| `GET https://qu.ax/x/<name>.7z` with `Referer: https://qu.ax/<name>` | download | `200`, the bytes; `404` when gone |

- **The extension:** qu.ax accepts only some extensions; `.bin`, `.pgp`,
  `.gpg`, `.asc`, `.dat` and `.enc` are refused, `.7z` and `.zip` are
  accepted. The ciphertext is uploaded as `data.7z`. It is not a 7z
  archive; the name only gets it past the list.
- **The Referer:** without it, `/x/...` redirects to the file page. The
  server sends the file page as Referer, as a visitor's browser does when
  clicking Download there. Not a captcha or bot check.
- **Duplicates:** qu.ax recognizes a file it already has by its hash and
  returns the existing one, with its own expiry. A reply with
  `duplicate: true` is refused (never seen with fresh ciphertext).
- The name must be 4 to 16 letters and digits (5 seen) at exactly
  `https://qu.ax/<name>`; checked again before every download.

## Limits and health

| What | Value | Where |
|---|---|---|
| Longest expiry through FileBunny | 6 days | `Quax.MaxExpiry` |
| Size | 100 MiB, FileBunny's limit | `FILEBUNNY_MAX_SIZE` |
| Transfers at a time, one transfer, traffic per day | as for every adapter | `remote.go` |
| Health check | every 12 hours, 1 KiB of random bytes; it stays at qu.ax for 7 days | `healthInterval` |
| Taken out of use | after the health check fails, or after 3 failed transfers in a row | `maxFailures` |

## Outgoing requests

Only `https://qu.ax`, port 443, with the checks of every adapter
(`storage/client.go`). Errors never contain the name or a URL.

## What qu.ax can see

This server's IP address, the ciphertext, its size and when it is uploaded
and downloaded. It cannot decrypt anything. Every file has a public page
at `https://qu.ax/<name>`; the names are short (5 letters and digits), so
someone who tries many could find files, and their pages (with ads and a
tracker, for whoever opens them). They only get ciphertext.

## Self-hosting

Off by default. Set `FILEBUNNY_QUAX=true` (with `deploy/ansible`:
`filebunny_quax: true`). No change to `connect-src`. Read the
[terms](https://qu.ax/tos) before you offer it, and decide whether the
`.7z` name and the Referer are acceptable to you.

## If qu.ax changes

- `GET /api/v1/storage` shows `available: false`; the log says why.
- `curl -F expiry=1 -F 'files[]=@data.7z' https://qu.ax/upload`, then
  `curl -e https://qu.ax/<name> -o out.7z https://qu.ax/x/<name>.7z`.
- `FILEBUNNY_LIVE_STORAGE=quax go test -run TestLive ./internal/storage`.
