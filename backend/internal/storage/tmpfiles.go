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

// tmpfilesDomain is tmpfiles.org's only host: API, pages and files.
const tmpfilesDomain = "tmpfiles.org"

// tmpfilesKeep is how long tmpfiles.org keeps every upload: the longest
// "expire" its API takes (48 hours). FileBunny asks for it always and
// stops handing a file out at its own, shorter expiry.
const tmpfilesKeep = 48 * time.Hour

// tmpfilesRef is the form of a reference: the ID tmpfiles.org gave out
// (12 letters and digits seen). The file name is always data.bin.
var tmpfilesRef = regexp.MustCompile(`^[A-Za-z0-9]{6,32}$`)

// Tmpfiles stores blobs at tmpfiles.org, which chooses the ID and keeps a
// file for at most 48 hours; it cannot delete one, so Delete does nothing.
// Its file page links the bytes through a signed link that is valid for a
// few minutes (/dl/<time>.<signature>/<id>/data.bin); the adapter reads
// that link from the page and nothing else. The page and the file send no
// CORS headers, so only this server can fetch them. Its terms allow 200
// uploads an hour per user; this server is one user for all its visitors.
type Tmpfiles struct {
	domain string
	http   *http.Client
	// dl matches the signed link on a file page.
	dl *regexp.Regexp
}

// tmpfilesOptions are seams for tests; production uses the defaults.
type tmpfilesOptions struct {
	domain string
	clientOptions
}

// NewTmpfiles returns the adapter for tmpfiles.org.
func NewTmpfiles() *Tmpfiles {
	return newTmpfiles(tmpfilesOptions{domain: tmpfilesDomain, clientOptions: publicClient(tmpfilesDomain)})
}

func newTmpfiles(o tmpfilesOptions) *Tmpfiles {
	q := regexp.QuoteMeta(o.domain)
	return &Tmpfiles{
		domain: o.domain,
		http:   newClient(o.clientOptions, nil),
		dl:     regexp.MustCompile(`"(?:https://` + q + `)?/dl/([0-9]{1,12}\.[0-9a-f]{8,128})/([A-Za-z0-9]{6,32})/data\.bin"`),
	}
}

// Name implements Remote.
func (t *Tmpfiles) Name() string { return "tmpfiles" }

// MaxExpiry implements Remote: an hour less than tmpfiles.org keeps a
// file, for a slow upload.
func (t *Tmpfiles) MaxExpiry() time.Duration { return tmpfilesKeep - time.Hour }

// MaxUploadsPerHour implements HourlyLimited: half of the 200 in the
// terms, so health checks and retries stay well within them.
func (t *Tmpfiles) MaxUploadsPerHour() int { return 100 }

// tmpfilesReply is the JSON answer to an upload.
type tmpfilesReply struct {
	Status string `json:"status"`
	Data   struct {
		URL string `json:"url"`
	} `json:"data"`
}

// Upload implements Remote: field "file" named data.bin, and "expire" at
// the maximum. The reply carries no size or checksum; the size is checked
// on download.
func (t *Tmpfiles) Upload(ctx context.Context, r io.Reader, size int64, _ [32]byte) (string, error) {
	fields := []field{{"expire", strconv.Itoa(int(tmpfilesKeep / time.Second))}}
	body, length, contentType, err := formBody(fields, "file", "data.bin", r, size)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+t.domain+"/api/v1/upload", body)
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
	var reply tmpfilesReply
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReplySize)).Decode(&reply); err != nil {
		return "", fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	if reply.Status != "success" {
		return "", fmt.Errorf("%w: upload not accepted", ErrUnavailable)
	}
	ref, ok := refFromURL(reply.Data.URL, t.domain, "/", "/data.bin", tmpfilesRef)
	if !ok {
		// Not logged: the URL would name the blob.
		return "", fmt.Errorf("%w: unexpected file URL", ErrUnavailable)
	}
	return ref, nil
}

// Download implements Remote: the file page, then its signed link.
func (t *Tmpfiles) Download(ctx context.Context, ref string, size int64) (io.ReadCloser, error) {
	if !tmpfilesRef.MatchString(ref) {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+t.domain+"/"+ref+"/data.bin", nil)
	if err != nil {
		return nil, err
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return nil, unavailable(err)
	}
	if resp.StatusCode == http.StatusNotFound {
		drain(resp.Body)
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		drain(resp.Body)
		return nil, fmt.Errorf("%w: page status %d", ErrUnavailable, resp.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxReplySize))
	drain(resp.Body)
	if err != nil {
		return nil, unavailable(err)
	}
	signed := ""
	for _, m := range t.dl.FindAllSubmatch(page, -1) {
		if string(m[2]) == ref {
			signed = string(m[1])
			break
		}
	}
	if signed == "" {
		return nil, fmt.Errorf("%w: no download link on the file page", ErrUnavailable)
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, "https://"+t.domain+"/dl/"+signed+"/"+ref+"/data.bin", nil)
	if err != nil {
		return nil, err
	}
	resp, err = t.http.Do(req)
	if err != nil {
		return nil, unavailable(err)
	}
	return blobReply(resp, size)
}

// Delete implements Remote. tmpfiles.org cannot delete a file; it expires
// 48 hours after the upload.
func (t *Tmpfiles) Delete(context.Context, string) error { return nil }
