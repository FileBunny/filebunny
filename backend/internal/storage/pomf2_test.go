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
)

// fakePomf2 imitates pomf2.lain.la: the Pomf upload API and /f/ files.
type fakePomf2 struct {
	mu    sync.Mutex
	blobs map[string][]byte
	next  int
	// url overrides the file URL in the reply ("%s" is the name).
	url string
	// size overrides the size in the reply.
	size int64
	// fail answers uploads with success false.
	fail bool
	// html makes downloads answer with a web page.
	html bool
	// big makes the upload reply larger than any reply may be.
	big bool
	// field and filename of the last upload, and the User-Agents seen.
	field, filename string
	agents          []string
}

func (f *fakePomf2) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agents = append(f.agents, r.UserAgent())
	if r.Host != "pomf2.lain.la" {
		w.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/upload.php":
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		for name, files := range r.MultipartForm.File {
			f.field, f.filename = name, files[0].Filename
			file, _ := files[0].Open()
			data, _ := io.ReadAll(file)
			f.next++
			n := fmt.Sprintf("abcde%03d", f.next)
			f.blobs[n] = data
			size := int64(len(data))
			if f.size != 0 {
				size = f.size
			}
			u := "https://pomf2.lain.la/f/" + n + ".bin"
			if f.url != "" {
				u = fmt.Sprintf(f.url, n)
			}
			w.Header().Set("Content-Type", "application/json; charset=UTF-8")
			if f.big {
				io.WriteString(w, `{"pad":"`+strings.Repeat("x", maxReplySize)+`"}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"success": !f.fail,
				"files":   []map[string]any{{"hash": "0123", "name": files[0].Filename, "url": u, "size": size}},
			})
		}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/f/"):
		blob, ok := f.blobs[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/f/"), ".bin")]
		if !ok {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.html {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<html>maintenance</html>")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(blob)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newTestPomf2(t *testing.T, change ...func(*pomf2Options)) (*Pomf2, *fakePomf2) {
	t.Helper()
	fake := &fakePomf2{blobs: map[string][]byte{}}
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	o := pomf2Options{domain: "pomf2.lain.la", clientOptions: testClient(srv, "pomf2.lain.la")}
	for _, c := range change {
		c(&o)
	}
	return newPomf2(o), fake
}

func pomf2Upload(t *testing.T, a *Pomf2, body string) (string, error) {
	return a.Upload(t.Context(), strings.NewReader(body), int64(len(body)), sha256.Sum256([]byte(body)))
}

func TestPomf2RoundTrip(t *testing.T) {
	a, fake := newTestPomf2(t)
	ref, err := pomf2Upload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if !pomf2Ref.MatchString(ref) {
		t.Errorf("ref %q", ref)
	}
	if fake.field != "files[]" || fake.filename != "data.bin" {
		t.Errorf("uploaded as field %q, file %q", fake.field, fake.filename)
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
	// Its own User-Agent on every request, never Go's default.
	for _, ua := range fake.agents {
		if ua != pomf2UserAgent {
			t.Errorf("User-Agent %q, want %q", ua, pomf2UserAgent)
		}
	}
	// Permanent storage: Delete succeeds, the file stays.
	if err := a.Delete(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.blobs[ref]; !ok {
		t.Error("blob gone after Delete")
	}
	clear(fake.blobs)
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed by the service: %v, want ErrNotFound", err)
	}
}

func TestPomf2ReplyChecked(t *testing.T) {
	cases := map[string]func(*fakePomf2){
		"other host":     func(f *fakePomf2) { f.url = "https://attacker.example/f/%s.bin" },
		"pomf":           func(f *fakePomf2) { f.url = "https://pomf.lain.la/f/%s.bin" },
		"port":           func(f *fakePomf2) { f.url = "https://pomf2.lain.la:8443/f/%s.bin" },
		"http":           func(f *fakePomf2) { f.url = "http://pomf2.lain.la/f/%s.bin" },
		"query":          func(f *fakePomf2) { f.url = "https://pomf2.lain.la/f/%s.bin?a=b" },
		"no prefix":      func(f *fakePomf2) { f.url = "https://pomf2.lain.la/%s.bin" },
		"path":           func(f *fakePomf2) { f.url = "https://pomf2.lain.la/f/../%s.bin" },
		"extension":      func(f *fakePomf2) { f.url = "https://pomf2.lain.la/f/%s.html" },
		"wrong size":     func(f *fakePomf2) { f.size = 3 },
		"not accepted":   func(f *fakePomf2) { f.fail = true },
		"reply too long": func(f *fakePomf2) { f.big = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			a, fake := newTestPomf2(t)
			change(fake)
			if _, err := pomf2Upload(t, a, "ciphertext"); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestPomf2InvalidReference(t *testing.T) {
	a, _ := newTestPomf2(t)
	for _, ref := range []string{"", "abc", "../abcdefgh", "abcdefgh.bin", "abcdefgh/x", "abcdefgh?x", strings.Repeat("a", 20)} {
		if _, err := a.Download(t.Context(), ref, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("ref %q: %v, want ErrNotFound", ref, err)
		}
	}
}

func TestPomf2DownloadChecked(t *testing.T) {
	a, fake := newTestPomf2(t)
	ref, err := pomf2Upload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Download(t.Context(), ref, 11); !errors.Is(err, errSize) {
		t.Errorf("wrong size: %v, want errSize", err)
	}
	fake.html = true
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), ref) {
		t.Errorf("web page: %v, want ErrUnavailable without the name", err)
	}
}

func TestPomf2BlockedAddress(t *testing.T) {
	a, _ := newTestPomf2(t, func(o *pomf2Options) {
		o.allowed = func(a netip.Addr) bool { return !a.IsLoopback() }
	})
	if _, err := pomf2Upload(t, a, "x"); !errors.Is(err, errBlocked) {
		t.Errorf("err %v, want errBlocked", err)
	}
	if _, err := a.Download(t.Context(), "abcdefgh", 1); !errors.Is(err, errBlocked) || strings.Contains(err.Error(), "abcdefgh") {
		t.Errorf("client error %q, want errBlocked without the name", err)
	}
}
