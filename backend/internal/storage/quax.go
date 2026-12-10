package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// quaxDomain is qu.ax's only host.
const quaxDomain = "qu.ax"

// quaxKeepDays is the expiry FileBunny asks qu.ax for: one of the 1, 7,
// 30 or 365 days its upload form offers.
const quaxKeepDays = 7

// quaxExt is the extension blobs are uploaded under. qu.ax accepts only
// some extensions (not .bin, .pgp, .gpg, .asc or .dat; seen 2026-12-10);
// .7z is accepted and says nothing about the content.
const quaxExt = ".7z"

// quaxRef is the form of a reference: the name qu.ax gave out (5 letters
// and digits seen).
var quaxRef = regexp.MustCompile(`^[A-Za-z0-9]{4,16}$`)

// Quax stores blobs at qu.ax, which chooses the name and keeps a file for
// the days asked for; it cannot delete one, so Delete does nothing. The
// file itself (/x/<name>.7z) is only served with a Referer from qu.ax
// (hotlink protection), which a browser on another site cannot send, so
// only this server can fetch it; it sends the file page as Referer, as a
// visitor clicking Download does.
type Quax struct {
	domain string
	http   *http.Client
}

// quaxOptions are seams for tests; production uses the defaults.
type quaxOptions struct {
	domain string
	clientOptions
}

// NewQuax returns the adapter for qu.ax.
func NewQuax() *Quax {
	return newQuax(quaxOptions{domain: quaxDomain, clientOptions: publicClient(quaxDomain)})
}

func newQuax(o quaxOptions) *Quax {
	return &Quax{domain: o.domain, http: newClient(o.clientOptions, nil)}
}

// Name implements Remote.
func (q *Quax) Name() string { return "quax" }

// MaxExpiry implements Remote: a day less than FileBunny asks qu.ax to
// keep a file.
func (q *Quax) MaxExpiry() time.Duration { return (quaxKeepDays - 1) * 24 * time.Hour }

// quaxReply is the JSON answer to an upload.
type quaxReply struct {
	Success bool `json:"success"`
	Files   []struct {
		URL       string `json:"url"`
		Size      int64  `json:"size"`
		Duplicate bool   `json:"duplicate"`
	} `json:"files"`
}

// Upload implements Remote: field "files[]" named data.7z, and "expiry".
// The reply must name one new file of the right size. A duplicate (qu.ax
// recognizes a file it already has by its hash) is refused: it would keep
// that file's own expiry.
func (q *Quax) Upload(ctx context.Context, r io.Reader, size int64, _ [32]byte) (string, error) {
	fields := []field{{"expiry", strconv.Itoa(quaxKeepDays)}}
	body, length, contentType, err := formBody(fields, "files[]", "data"+quaxExt, r, size)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+q.domain+"/upload", body)
	if err != nil {
		return "", err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	resp, err := q.http.Do(req)
	if err != nil {
		return "", unavailable(err)
	}
	defer drain(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: upload status %d", ErrUnavailable, resp.StatusCode)
	}
	var reply quaxReply
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReplySize)).Decode(&reply); err != nil {
		return "", fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	if !reply.Success || len(reply.Files) != 1 {
		return "", fmt.Errorf("%w: upload not accepted", ErrUnavailable)
	}
	if reply.Files[0].Duplicate {
		return "", fmt.Errorf("%w: the service already had this file", ErrUnavailable)
	}
	if reply.Files[0].Size != size {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, errSize)
	}
	ref, ok := refFromURL(reply.Files[0].URL, q.domain, "/", "", quaxRef)
	if !ok {
		// Not logged: the URL would name the blob.
		return "", fmt.Errorf("%w: unexpected file URL", ErrUnavailable)
	}
	return ref, nil
}

// Download implements Remote, with the file page as Referer.
func (q *Quax) Download(ctx context.Context, ref string, size int64) (io.ReadCloser, error) {
	if !quaxRef.MatchString(ref) {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+q.domain+"/x/"+ref+quaxExt, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://"+q.domain+"/"+ref)
	resp, err := q.http.Do(req)
	if err != nil {
		return nil, unavailable(err)
	}
	return blobReply(resp, size)
}

// Delete implements Remote. qu.ax cannot delete a file; it expires
// quaxKeepDays after the upload.
func (q *Quax) Delete(context.Context, string) error { return nil }
