package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

// tempshDomain is temp.sh's only host.
const tempshDomain = "temp.sh"

// tempshKeep is how long temp.sh keeps every file: 3 days, not adjustable.
const tempshKeep = 72 * time.Hour

// tempshRef is the form of a reference: the code temp.sh gave out (5
// letters and digits seen). The file name is always data.bin.
var tempshRef = regexp.MustCompile(`^[A-Za-z0-9]{4,16}$`)

// Tempsh stores blobs at temp.sh, which chooses the code and keeps every
// file for 3 days; it cannot delete one, so Delete does nothing. A GET of
// the file URL answers with a page; a POST to it, as the page's download
// button sends, answers with the bytes. No CORS headers, so only this
// server can fetch them. temp.sh publishes no terms.
type Tempsh struct {
	domain string
	http   *http.Client
}

// tempshOptions are seams for tests; production uses the defaults.
type tempshOptions struct {
	domain string
	clientOptions
}

// NewTempsh returns the adapter for temp.sh.
func NewTempsh() *Tempsh {
	return newTempsh(tempshOptions{domain: tempshDomain, clientOptions: publicClient(tempshDomain)})
}

func newTempsh(o tempshOptions) *Tempsh {
	return &Tempsh{domain: o.domain, http: newClient(o.clientOptions, nil)}
}

// Name implements Remote.
func (t *Tempsh) Name() string { return "tempsh" }

// MaxExpiry implements Remote: a day less than temp.sh keeps a file, so
// the choices stay whole days and a slow upload has room.
func (t *Tempsh) MaxExpiry() time.Duration { return tempshKeep - 24*time.Hour }

// Upload implements Remote: field "file" named data.bin. The reply is the
// file URL as plain text, without size or checksum; the size is checked on
// download.
func (t *Tempsh) Upload(ctx context.Context, r io.Reader, size int64, _ [32]byte) (string, error) {
	body, length, contentType, err := formBody(nil, "file", "data.bin", r, size)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+t.domain+"/upload", body)
	if err != nil {
		return "", err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	resp, err := t.http.Do(req)
	if err != nil {
		return "", unavailable(err)
	}
	defer drain(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: upload status %d", ErrUnavailable, resp.StatusCode)
	}
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxReplySize+1))
	if err != nil || len(reply) > maxReplySize {
		return "", fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	ref, ok := refFromURL(string(bytes.TrimSpace(reply)), t.domain, "/", "/data.bin", tempshRef)
	if !ok {
		// Not logged: the URL would name the blob.
		return "", fmt.Errorf("%w: unexpected file URL", ErrUnavailable)
	}
	return ref, nil
}

// Download implements Remote: an empty POST to the file URL.
func (t *Tempsh) Download(ctx context.Context, ref string, size int64) (io.ReadCloser, error) {
	if !tempshRef.MatchString(ref) {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+t.domain+"/"+ref+"/data.bin", http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return nil, unavailable(err)
	}
	return blobReply(resp, size)
}

// Delete implements Remote. temp.sh cannot delete a file; it expires 3
// days after the upload.
func (t *Tempsh) Delete(context.Context, string) error { return nil }
