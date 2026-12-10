package storage

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeQuax imitates qu.ax: a JSON upload API with an extension allowlist,
// and files served only with a Referer from qu.ax.
type fakeQuax struct {
	mu    sync.Mutex
	blobs map[string][]byte
	next  int
	// url overrides the file URL in the reply ("%s" is the name).
	url string
	// size overrides the size in the reply.
	size int64
	// fail answers with success false; dupe marks the file a duplicate.
	fail, dupe bool
	// big makes the upload reply larger than any reply may be.
	big bool
	// field, filename and expiry of the last upload.
	field, filename, expiry string
}

func (f *fakeQuax) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Host != "qu.ax" {
		w.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/upload":
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		f.expiry = r.FormValue("expiry")
		for name, files := range r.MultipartForm.File {
			f.field, f.filename = name, files[0].Filename
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if !strings.HasSuffix(f.filename, ".7z") {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"message":"file type is not allowed","success":false}`)
				return
			}
			file, _ := files[0].Open()
			data, _ := io.ReadAll(file)
			f.next++
			n := fmt.Sprintf("Ab%03d", f.next)
			f.blobs[n] = data
			size := int64(len(data))
			if f.size != 0 {
				size = f.size
			}
			u := "https://qu.ax/" + n
			if f.url != "" {
				u = fmt.Sprintf(f.url, n)
			}
			if f.big {
				io.WriteString(w, `{"pad":"`+strings.Repeat("x", maxReplySize)+`"}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"success": !f.fail,
				"files":   []map[string]any{{"duplicate": f.dupe, "file_name": n, "hash": "0123", "size": size, "url": u}},
			})
		}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/x/"):
		n := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/x/"), ".7z")
		blob, ok := f.blobs[n]
		if !ok {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !strings.HasPrefix(r.Referer(), "https://qu.ax/") {
			http.Redirect(w, r, "https://qu.ax/"+n, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/x-7z-compressed")
		w.Write(blob)
	case r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html>qu.ax - file page</html>")
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newTestQuax(t *testing.T, change ...func(*quaxOptions)) (*Quax, *fakeQuax) {
	t.Helper()
	fake := &fakeQuax{blobs: map[string][]byte{}}
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	o := quaxOptions{domain: "qu.ax", clientOptions: testClient(srv, "qu.ax")}
	for _, c := range change {
		c(&o)
	}
	return newQuax(o), fake
}

func quaxUpload(t *testing.T, a *Quax, body string) (string, error) {
	return a.Upload(t.Context(), strings.NewReader(body), int64(len(body)), sha256.Sum256([]byte(body)))
}

func TestQuaxRoundTrip(t *testing.T) {
	a, fake := newTestQuax(t)
	ref, err := quaxUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if !quaxRef.MatchString(ref) {
		t.Errorf("ref %q", ref)
	}
	if fake.field != "files[]" || fake.filename != "data.7z" || fake.expiry != "7" {
		t.Errorf("uploaded as field %q, file %q, expiry %q", fake.field, fake.filename, fake.expiry)
	}
	if a.MaxExpiry() >= quaxKeepDays*24*time.Hour {
		t.Errorf("max expiry %v, want less than %d days", a.MaxExpiry(), quaxKeepDays)
	}

	rc, err := a.Download(t.Context(), ref, int64(len("ciphertext")))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || string(data) != "ciphertext" {
		t.Fatalf("download %q, %v", data, err)
	}

	if err := a.Delete(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	clear(fake.blobs) // as when it expires
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("after expiry: %v, want ErrNotFound", err)
	}
}

func TestQuaxReplyChecked(t *testing.T) {
	cases := map[string]func(*fakeQuax){
		"other host":     func(f *fakeQuax) { f.url = "https://attacker.example/%s" },
		"sub domain":     func(f *fakeQuax) { f.url = "https://x.qu.ax/%s" },
		"port":           func(f *fakeQuax) { f.url = "https://qu.ax:8443/%s" },
		"http":           func(f *fakeQuax) { f.url = "http://qu.ax/%s" },
		"query":          func(f *fakeQuax) { f.url = "https://qu.ax/%s?a=b" },
		"path":           func(f *fakeQuax) { f.url = "https://qu.ax/x/%s" },
		"extension":      func(f *fakeQuax) { f.url = "https://qu.ax/%s.7z" },
		"wrong size":     func(f *fakeQuax) { f.size = 3 },
		"not accepted":   func(f *fakeQuax) { f.fail = true },
		"duplicate":      func(f *fakeQuax) { f.dupe = true },
		"reply too long": func(f *fakeQuax) { f.big = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			a, fake := newTestQuax(t)
			change(fake)
			if _, err := quaxUpload(t, a, "ciphertext"); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestQuaxInvalidReference(t *testing.T) {
	a, _ := newTestQuax(t)
	for _, ref := range []string{"", "abc", "../abcd", "abcd/x", "abcd.7z", "abcd?x", strings.Repeat("a", 20)} {
		if _, err := a.Download(t.Context(), ref, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("ref %q: %v, want ErrNotFound", ref, err)
		}
	}
}

// Without the Referer qu.ax redirects to the file page: a web page, so
// unavailable, and never served as the file.
func TestQuaxDownloadChecked(t *testing.T) {
	a, fake := newTestQuax(t)
	ref, err := quaxUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Download(t.Context(), ref, 11); !errors.Is(err, errSize) {
		t.Errorf("wrong size: %v, want errSize", err)
	}
	fake.blobs["Zz999"] = []byte("x")
	req, _ := http.NewRequest(http.MethodGet, "https://qu.ax/x/Zz999.7z", nil)
	resp, err := a.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blobReply(resp, 1); !errors.Is(err, ErrUnavailable) {
		t.Errorf("without Referer: %v, want ErrUnavailable", err)
	}
}

func TestQuaxBlockedAddress(t *testing.T) {
	a, _ := newTestQuax(t, func(o *quaxOptions) {
		o.allowed = func(a netip.Addr) bool { return !a.IsLoopback() }
	})
	if _, err := quaxUpload(t, a, "x"); !errors.Is(err, errBlocked) {
		t.Errorf("err %v, want errBlocked", err)
	}
	if _, err := a.Download(t.Context(), "AbCdE", 1); !errors.Is(err, errBlocked) || strings.Contains(err.Error(), "AbCdE") {
		t.Errorf("client error %q, want errBlocked without the name", err)
	}
}
