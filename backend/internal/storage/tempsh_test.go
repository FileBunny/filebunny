package storage

import (
	"crypto/sha256"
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

// fakeTempsh imitates temp.sh: uploads answer with the URL as text, a GET
// of the file URL with a page, a POST with the bytes.
type fakeTempsh struct {
	mu    sync.Mutex
	blobs map[string][]byte
	next  int
	// reply overrides the upload reply ("%s" is the code).
	reply string
	// html makes downloads answer with a web page.
	html bool
	// big makes the upload reply larger than any reply may be.
	big bool
	// field and filename of the last upload, its Content-Length, and the
	// method of the last download.
	field, filename, method string
	length                  int64
}

func (f *fakeTempsh) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Host != "temp.sh" {
		w.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/upload":
		f.length = r.ContentLength
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		for name, files := range r.MultipartForm.File {
			f.field, f.filename = name, files[0].Filename
			file, _ := files[0].Open()
			data, _ := io.ReadAll(file)
			f.next++
			code := fmt.Sprintf("Ab%03d", f.next)
			f.blobs[code] = data
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			switch {
			case f.big:
				io.WriteString(w, strings.Repeat("x", maxReplySize+1))
			case f.reply != "":
				fmt.Fprintf(w, f.reply, code)
			default:
				fmt.Fprintf(w, "https://temp.sh/%s/%s\n", code, files[0].Filename)
			}
		}
	case strings.HasSuffix(r.URL.Path, "/data.bin"):
		f.method = r.Method
		code := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/data.bin")
		blob, ok := f.blobs[code]
		if !ok {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "<title>404 Not Found</title>")
			return
		}
		if r.Method != http.MethodPost || f.html {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<html>Temp.sh | data.bin</html>")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(blob)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newTestTempsh(t *testing.T, change ...func(*tempshOptions)) (*Tempsh, *fakeTempsh) {
	t.Helper()
	fake := &fakeTempsh{blobs: map[string][]byte{}}
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	o := tempshOptions{domain: "temp.sh", clientOptions: testClient(srv, "temp.sh")}
	for _, c := range change {
		c(&o)
	}
	return newTempsh(o), fake
}

func tempshUpload(t *testing.T, a *Tempsh, body string) (string, error) {
	return a.Upload(t.Context(), strings.NewReader(body), int64(len(body)), sha256.Sum256([]byte(body)))
}

func TestTempshRoundTrip(t *testing.T) {
	a, fake := newTestTempsh(t)
	ref, err := tempshUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if !tempshRef.MatchString(ref) {
		t.Errorf("ref %q", ref)
	}
	if fake.field != "file" || fake.filename != "data.bin" {
		t.Errorf("uploaded as field %q, file %q", fake.field, fake.filename)
	}
	if fake.length <= int64(len("ciphertext")) {
		t.Errorf("Content-Length %d, want the whole form", fake.length)
	}
	if a.MaxExpiry() >= tempshKeep {
		t.Errorf("max expiry %v, want less than %v", a.MaxExpiry(), tempshKeep)
	}

	rc, err := a.Download(t.Context(), ref, int64(len("ciphertext")))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || string(data) != "ciphertext" || fake.method != http.MethodPost {
		t.Fatalf("download %q, %v, by %s", data, err, fake.method)
	}

	if err := a.Delete(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	clear(fake.blobs) // as when it expires
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("after expiry: %v, want ErrNotFound", err)
	}
}

func TestTempshReplyChecked(t *testing.T) {
	cases := map[string]func(*fakeTempsh){
		"other host":     func(f *fakeTempsh) { f.reply = "https://attacker.example/%s/data.bin" },
		"sub domain":     func(f *fakeTempsh) { f.reply = "https://x.temp.sh/%s/data.bin" },
		"port":           func(f *fakeTempsh) { f.reply = "https://temp.sh:8443/%s/data.bin" },
		"http":           func(f *fakeTempsh) { f.reply = "http://temp.sh/%s/data.bin" },
		"query":          func(f *fakeTempsh) { f.reply = "https://temp.sh/%s/data.bin?a=b" },
		"path":           func(f *fakeTempsh) { f.reply = "https://temp.sh/../%s/data.bin" },
		"other name":     func(f *fakeTempsh) { f.reply = "https://temp.sh/%s/other.bin" },
		"two lines":      func(f *fakeTempsh) { f.reply = "https://temp.sh/%s/data.bin\nhttps://temp.sh/x/data.bin" },
		"error text":     func(f *fakeTempsh) { f.reply = "upload failed %s" },
		"reply too long": func(f *fakeTempsh) { f.big = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			a, fake := newTestTempsh(t)
			change(fake)
			if _, err := tempshUpload(t, a, "ciphertext"); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestTempshInvalidReference(t *testing.T) {
	a, _ := newTestTempsh(t)
	for _, ref := range []string{"", "abc", "../abcd", "abcd/x", "abcd?x", strings.Repeat("a", 20)} {
		if _, err := a.Download(t.Context(), ref, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("ref %q: %v, want ErrNotFound", ref, err)
		}
	}
}

func TestTempshDownloadChecked(t *testing.T) {
	a, fake := newTestTempsh(t)
	ref, err := tempshUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Download(t.Context(), ref, 11); !errors.Is(err, errSize) {
		t.Errorf("wrong size: %v, want errSize", err)
	}
	fake.html = true
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), ref) {
		t.Errorf("web page: %v, want ErrUnavailable without the code", err)
	}
}

func TestTempshBlockedAddress(t *testing.T) {
	a, _ := newTestTempsh(t, func(o *tempshOptions) {
		o.allowed = func(a netip.Addr) bool { return !a.IsLoopback() }
	})
	if _, err := tempshUpload(t, a, "x"); !errors.Is(err, errBlocked) {
		t.Errorf("err %v, want errBlocked", err)
	}
	if _, err := a.Download(t.Context(), "AbCdE", 1); !errors.Is(err, errBlocked) || strings.Contains(err.Error(), "AbCdE") {
		t.Errorf("client error %q, want errBlocked without the code", err)
	}
}
