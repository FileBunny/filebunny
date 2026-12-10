package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

// pomf2Domain is the Pomf clone at lain.la; uploads and files share it.
const pomf2Domain = "pomf2.lain.la"

// pomf2UserAgent is sent instead of Go's default, which pomf2.lain.la
// refuses (403, seen 2026-12-10). It names the protocol only: not a
// browser, not another tool, not FileBunny (decision of the maintainer).
const pomf2UserAgent = "pomf-client/1.0"

// pomf2Ref is the form of a reference: the name the service gave out (8
// lowercase letters and digits seen), without the .bin it serves it under.
var pomf2Ref = regexp.MustCompile(`^[A-Za-z0-9]{6,16}$`)

// Pomf2 stores blobs at pomf2.lain.la, which chooses the name and keeps
// every file **permanently**: it has no expiry and no way to delete
// ("All files are kept permanently", FAQ), so Delete does nothing and
// the ciphertext stays there after FileBunny stops handing it out. The
// files send no CORS headers, so only this server can fetch them.
type Pomf2 struct {
	domain string
	http   *http.Client
}

// pomf2Options are seams for tests; production uses the defaults.
type pomf2Options struct {
	domain string
	clientOptions
}

// NewPomf2 returns the adapter for pomf2.lain.la.
func NewPomf2() *Pomf2 {
	return newPomf2(pomf2Options{domain: pomf2Domain, clientOptions: publicClient(pomf2Domain)})
}

func newPomf2(o pomf2Options) *Pomf2 {
	return &Pomf2{domain: o.domain, http: newClient(o.clientOptions, nil)}
}

// Name implements Remote.
func (p *Pomf2) Name() string { return "pomf2" }

// MaxExpiry implements Remote. The service keeps files for ever, so the
// server's own maximum (FILEBUNNY_MAX_EXPIRY) is the limit.
func (p *Pomf2) MaxExpiry() time.Duration { return 365 * 24 * time.Hour }

// pomf2Reply is the JSON answer to an upload (the Pomf format).
type pomf2Reply struct {
	Success bool `json:"success"`
	Files   []struct {
		URL  string `json:"url"`
		Size int64  `json:"size"`
	} `json:"files"`
}

// Upload implements Remote: field "files[]" named data.bin. The reply must
// name one file of the right size at /f/<name>.bin.
func (p *Pomf2) Upload(ctx context.Context, r io.Reader, size int64, _ [32]byte) (string, error) {
	body, length, contentType, err := formBody(nil, "files[]", "data.bin", r, size)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+p.domain+"/upload.php", body)
	if err != nil {
		return "", err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", pomf2UserAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return "", unavailable(err)
	}
	defer drain(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: upload status %d", ErrUnavailable, resp.StatusCode)
	}
	var reply pomf2Reply
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReplySize)).Decode(&reply); err != nil {
		return "", fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	if !reply.Success || len(reply.Files) != 1 {
		return "", fmt.Errorf("%w: upload not accepted", ErrUnavailable)
	}
	if reply.Files[0].Size != size {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, errSize)
	}
	ref, ok := refFromURL(reply.Files[0].URL, p.domain, "/f/", ".bin", pomf2Ref)
	if !ok {
		// Not logged: the URL would name the blob.
		return "", fmt.Errorf("%w: unexpected file URL", ErrUnavailable)
	}
	return ref, nil
}

// Download implements Remote.
func (p *Pomf2) Download(ctx context.Context, ref string, size int64) (io.ReadCloser, error) {
	if !pomf2Ref.MatchString(ref) {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.domain+"/f/"+ref+".bin", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", pomf2UserAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, unavailable(err)
	}
	return blobReply(resp, size)
}

// Delete implements Remote. pomf2.lain.la cannot delete a file and keeps
// it permanently.
func (p *Pomf2) Delete(context.Context, string) error { return nil }
