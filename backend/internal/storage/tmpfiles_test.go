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

// fakeTmpfiles imitates tmpfiles.org: the upload API, file pages with a
// signed link, and the signed downloads.
type fakeTmpfiles struct {
	mu    sync.Mutex
	blobs map[string][]byte
	next  int
	// url overrides the file URL in the reply ("%s" is the ID).
	url string
	// status overrides the reply's status field.
	status string
	// page overrides the file page ("%s" is the ID).
	page string
	// htmlFile makes signed downloads answer with a web page.
	htmlFile bool
	// big makes the upload reply larger than any reply may be.
	big bool
	// field, filename and expire of the last upload, and its Content-Length.
	field, filename, expire string
	length                  int64
}

const fakeSignature = "1796937611.a84d0aee4f701cc8"

func (f *fakeTmpfiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Host != "tmpfiles.org" {
		w.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/upload":
		f.length = r.ContentLength
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		f.expire = r.FormValue("expire")
		for name, files := range r.MultipartForm.File {
			f.field, f.filename = name, files[0].Filename
			file, _ := files[0].Open()
			data, _ := io.ReadAll(file)
			f.next++
			id := fmt.Sprintf("wAbCdE%06d", f.next)
			f.blobs[id] = data
			u := "https://tmpfiles.org/" + id + "/data.bin"
			if f.url != "" {
				u = fmt.Sprintf(f.url, id)
			}
			status := "success"
			if f.status != "" {
				status = f.status
			}
			w.Header().Set("Content-Type", "application/json")
			if f.big {
				io.WriteString(w, `{"pad":"`+strings.Repeat("x", maxReplySize)+`"}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"status": status, "data": map[string]any{"url": u}})
		}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/dl/"):
		parts := strings.Split(r.URL.Path, "/") // "", "dl", sig, id, name
		blob, ok := f.blobs[parts[3]]
		if len(parts) != 5 || parts[2] != fakeSignature || !ok {
			http.Redirect(w, r, "/"+parts[len(parts)-2]+"/data.bin", http.StatusFound)
			return
		}
		if f.htmlFile {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<html>nope</html>")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(blob)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/data.bin"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/data.bin")
		if _, ok := f.blobs[id]; !ok {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "<html>not found</html>")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if f.page != "" {
			fmt.Fprintf(w, f.page, id)
			return
		}
		fmt.Fprintf(w, `<html><a class="download" href="https://tmpfiles.org/dl/%s/%s/data.bin">Download</a></html>`, fakeSignature, id)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newTestTmpfiles(t *testing.T, change ...func(*tmpfilesOptions)) (*Tmpfiles, *fakeTmpfiles) {
	t.Helper()
	fake := &fakeTmpfiles{blobs: map[string][]byte{}}
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	o := tmpfilesOptions{domain: "tmpfiles.org", clientOptions: testClient(srv, "tmpfiles.org")}
	for _, c := range change {
		c(&o)
	}
	return newTmpfiles(o), fake
}

func tmpfilesUpload(t *testing.T, a *Tmpfiles, body string) (string, error) {
	return a.Upload(t.Context(), strings.NewReader(body), int64(len(body)), sha256.Sum256([]byte(body)))
}

func TestTmpfilesRoundTrip(t *testing.T) {
	a, fake := newTestTmpfiles(t)
	ref, err := tmpfilesUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if !tmpfilesRef.MatchString(ref) {
		t.Errorf("ref %q", ref)
	}
	if fake.field != "file" || fake.filename != "data.bin" || fake.expire != "172800" {
		t.Errorf("uploaded as field %q, file %q, expire %q", fake.field, fake.filename, fake.expire)
	}
	if fake.length <= int64(len("ciphertext")) {
		t.Errorf("Content-Length %d, want the whole form", fake.length)
	}
	if a.MaxExpiry() >= tmpfilesKeep {
		t.Errorf("max expiry %v, want less than %v", a.MaxExpiry(), tmpfilesKeep)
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

	// tmpfiles.org cannot delete: Delete succeeds and the file stays.
	if err := a.Delete(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	clear(fake.blobs) // as when it expires
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("after expiry: %v, want ErrNotFound", err)
	}
}

func TestTmpfilesReplyChecked(t *testing.T) {
	cases := map[string]func(*fakeTmpfiles){
		"other host":     func(f *fakeTmpfiles) { f.url = "https://attacker.example/%s/data.bin" },
		"sub domain":     func(f *fakeTmpfiles) { f.url = "https://x.tmpfiles.org/%s/data.bin" },
		"port":           func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org:8443/%s/data.bin" },
		"http":           func(f *fakeTmpfiles) { f.url = "http://tmpfiles.org/%s/data.bin" },
		"user info":      func(f *fakeTmpfiles) { f.url = "https://x@tmpfiles.org/%s/data.bin" },
		"query":          func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/%s/data.bin?a=b" },
		"empty query":    func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/%s/data.bin?" },
		"fragment":       func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/%s/data.bin#x" },
		"path":           func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/../%s/data.bin" },
		"escaped":        func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/%s%%2Fx/data.bin" },
		"other name":     func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/%s/data.html" },
		"dl link":        func(f *fakeTmpfiles) { f.url = "https://tmpfiles.org/dl/%s/data.bin" },
		"not accepted":   func(f *fakeTmpfiles) { f.status = "error" },
		"reply too long": func(f *fakeTmpfiles) { f.big = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			a, fake := newTestTmpfiles(t)
			change(fake)
			if _, err := tmpfilesUpload(t, a, "ciphertext"); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestTmpfilesInvalidReference(t *testing.T) {
	a, _ := newTestTmpfiles(t)
	for _, ref := range []string{"", "abc", "../abcdefgh", "abcdefgh/x", "abcdefgh?x", strings.Repeat("a", 40), "dl"} {
		if _, err := a.Download(t.Context(), ref, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("ref %q: %v, want ErrNotFound", ref, err)
		}
	}
}

// Only a signed link for this very ID on tmpfiles.org itself is followed.
func TestTmpfilesSignedLinkChecked(t *testing.T) {
	cases := map[string]string{
		"no link":       `<html>nothing</html>`,
		"other ID":      `<a href="https://tmpfiles.org/dl/` + fakeSignature + `/wOtherId0001/data.bin">`,
		"other host":    `<a href="https://attacker.example/dl/` + fakeSignature + `/%s/data.bin">`,
		"bad signature": `<a href="https://tmpfiles.org/dl/x.y/%s/data.bin">`,
		"other name":    `<a href="https://tmpfiles.org/dl/` + fakeSignature + `/%s/data.html">`,
	}
	for name, page := range cases {
		t.Run(name, func(t *testing.T) {
			a, fake := newTestTmpfiles(t)
			ref, err := tmpfilesUpload(t, a, "ciphertext")
			if err != nil {
				t.Fatal(err)
			}
			fake.page = page
			if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrUnavailable) {
				t.Errorf("err %v, want ErrUnavailable", err)
			}
		})
	}
	// A relative link works as well as an absolute one.
	a, fake := newTestTmpfiles(t)
	ref, _ := tmpfilesUpload(t, a, "ciphertext")
	fake.page = `<a href="/dl/` + fakeSignature + `/%s/data.bin">`
	rc, err := a.Download(t.Context(), ref, 10)
	if err != nil {
		t.Fatalf("relative link: %v", err)
	}
	rc.Close()
}

func TestTmpfilesDownloadChecked(t *testing.T) {
	a, fake := newTestTmpfiles(t)
	ref, err := tmpfilesUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Download(t.Context(), ref, 11); !errors.Is(err, errSize) {
		t.Errorf("wrong size: %v, want errSize", err)
	}
	fake.htmlFile = true
	if _, err := a.Download(t.Context(), ref, 10); !errors.Is(err, ErrUnavailable) {
		t.Errorf("web page: %v, want ErrUnavailable", err)
	}
}

func TestTmpfilesBlockedAddress(t *testing.T) {
	a, _ := newTestTmpfiles(t, func(o *tmpfilesOptions) {
		o.allowed = func(a netip.Addr) bool { return !a.IsLoopback() }
	})
	if _, err := tmpfilesUpload(t, a, "x"); !errors.Is(err, errBlocked) {
		t.Errorf("err %v, want errBlocked", err)
	}
}

// Errors never contain the ID (it ends up in logs), also when the HTTP
// client fails with a *url.Error, which names the URL.
func TestTmpfilesErrorsHideTheReference(t *testing.T) {
	a, fake := newTestTmpfiles(t)
	ref, err := tmpfilesUpload(t, a, "ciphertext")
	if err != nil {
		t.Fatal(err)
	}
	fake.page = `<a href="https://attacker.example/dl/` + fakeSignature + `/%s/data.bin">`
	if _, err := a.Download(t.Context(), ref, 10); err == nil || strings.Contains(err.Error(), ref) {
		t.Errorf("no link: error %q contains the ID", err)
	}
	fake.page = ""
	fake.htmlFile = true
	if _, err := a.Download(t.Context(), ref, 10); err == nil || strings.Contains(err.Error(), ref) {
		t.Errorf("web page: error %q contains the ID", err)
	}
	b, _ := newTestTmpfiles(t, func(o *tmpfilesOptions) {
		o.allowed = func(a netip.Addr) bool { return !a.IsLoopback() }
	})
	if _, err := b.Download(t.Context(), ref, 10); !errors.Is(err, errBlocked) || strings.Contains(err.Error(), ref) {
		t.Errorf("client error %q, want errBlocked without the ID", err)
	}
	fake.url = "https://attacker.example/%s/data.bin"
	if _, err := tmpfilesUpload(t, a, "ciphertext"); err == nil || strings.Contains(err.Error(), "wAbCdE") {
		t.Errorf("error %q contains the ID", err)
	}
}
