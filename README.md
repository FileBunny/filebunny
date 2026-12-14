# FileBunny

Encrypt in your browser with OpenPGP, share anonymously.

**Try it: <https://filebunny.eu>**

FileBunny encrypts text, files, photos and audio recordings in your browser
before anything is uploaded. The server only ever stores ciphertext. There
are no accounts, cookies, trackers or external scripts, and the server does
not store or log IP addresses. Everything is standard OpenPGP: the recipient
can decrypt in the browser or with `gpg`, without FileBunny's code.

## What it does

- **Send**: encrypt text, a file, a photo taken with the camera or audio
  recorded in the browser, with a password or with the recipient's public
  key. You get a share link that expires (up to 7 days), with an optional
  download limit (for example, one download), and a delete link.
- **Receive**: create an upload link for your public key. Anyone with the
  link can send you encrypted files; only you can open them, through a
  private management link.
- **Keys**: look up a recipient's key on keys.openpgp.org (from your
  browser) or through WKD, or load it from your device. Fingerprints are
  shown as text and as a QR code to compare. FileBunny can also create a
  key pair in your browser.
- **Optional extras**: mail the share link (fixed text, no sender name);
  keep the ciphertext at an external service instead of the FileBunny
  server, either through FileBunny or directly from your browser
  (Filebin); see [docs/storage](docs/storage/).
- **Integrity check**: every share link carries the SHA-256 of the
  ciphertext, and the recipient's browser decrypts nothing that does not
  match, wherever the file was kept.

Limits on filebunny.eu: 100 MiB of ciphertext per file, 7 days at most.
A short proof of work and per-visitor limits (on a daily-salted hash of the
address, in memory only) keep the service usable.

## What you have to trust

FileBunny protects your content against a curious or compromised server and
against leaked links: links never contain passwords or keys. It does
**not** protect against:

- **altered JavaScript**: if the site were compromised, the code your
  browser runs could read what you type. Check what a site serves (below)
  or use the single HTML file;
- **weak passwords**: anyone with the link can guess offline. A public key
  avoids this;
- **metadata**: the server sees sizes and times; your network and the
  hosting provider see your IP address, even though FileBunny does not
  store it. An external storage service sees the server's address, or
  yours with the direct route;
- **a wrong public key**: compare the fingerprint with the recipient
  through another channel.

The full threat model is in [docs/architecture.md](docs/architecture.md#threat-model).
The code had an independent external review and follow-up assessments,
besides AI-assisted reviews of our own; the findings and the accepted
residual risks are in [docs/security-review.md](docs/security-review.md).
It has not had a formal audit by a security firm.

## Verify it

Releases are built reproducibly, signed in GitHub Actions with artifact
attestations (Sigstore) and logged publicly. You can check that a site
serves exactly a release:

```sh
curl -s https://filebunny.eu/api/v1/version
scripts/verify-site.sh https://filebunny.eu
```

An hourly external watcher does the same for filebunny.eu. Each
[release](https://github.com/FileBunny/filebunny/releases) also has a
signed, self-contained `filebunny-<version>.html` that you can open from
your disk, so you do not depend on what the site serves at that moment.
See [docs/verify.md](docs/verify.md), including what this does not prove.

## Self-hosting

FileBunny runs with Docker Compose: a Go backend (standard library plus
SQLite) and Caddy with the built frontend, with signed images on GHCR.
An Ansible playbook for a hardened server is included.
See [docs/self-hosting.md](docs/self-hosting.md), including the privacy
checklist.

## Development

Requirements: Go (the toolchain pinned in `backend/go.mod` is downloaded
automatically), Node.js 24+, Docker.

```sh
make test        # backend + frontend checks, incl. gpg interoperability
make build       # backend binary + frontend bundle
make vuln        # govulncheck
make repro       # verify that backend and frontend builds are reproducible
docker compose up -d --build && scripts/smoke-test.sh
```

See [CLAUDE.md](CLAUDE.md) for conventions. Issues and pull requests are
welcome; please report vulnerabilities privately as described in
[SECURITY.md](SECURITY.md).

## Documentation

- [Architecture and threat model](docs/architecture.md): what is stored,
  what FileBunny does and does not protect against
- [API](docs/api.md)
- [Self-hosting](docs/self-hosting.md)
- [Verifying a site or release](docs/verify.md)
- [Releases](docs/release.md)
- [Security review](docs/security-review.md)
- [External storage](docs/storage/) and [mail relays](docs/mail/)
- [Reporting a vulnerability](SECURITY.md)

## License

[AGPL-3.0](LICENSE)
