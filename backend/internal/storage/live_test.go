package storage

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive talks to the real services: upload 1 KiB of random bytes,
// download, compare, delete, as the server's health check does. It only
// runs with FILEBUNNY_LIVE_STORAGE set, to a comma-separated list of
// adapter names or "all"; CI never sets it. Example:
//
//	FILEBUNNY_LIVE_STORAGE=tmpfiles,tempsh go test -run TestLive -v ./internal/storage
//
// Files at services that cannot delete stay there until they expire;
// at pomf2 for ever.
func TestLive(t *testing.T) {
	want := os.Getenv("FILEBUNNY_LIVE_STORAGE")
	if want == "" {
		t.Skip("set FILEBUNNY_LIVE_STORAGE to run against the real services")
	}
	remotes := []Remote{NewFilebin(), NewUguu(), NewTmpfiles(), NewTempsh(), NewQuax(), NewPomf2()}
	for _, r := range remotes {
		if want != "all" && !strings.Contains(","+want+",", ","+r.Name()+",") {
			continue
		}
		t.Run(r.Name(), func(t *testing.T) {
			probe := make([]byte, 1024)
			rand.Read(probe)
			ctx := t.Context()
			start := time.Now()
			ref, err := r.Upload(ctx, bytes.NewReader(probe), int64(len(probe)), sha256.Sum256(probe))
			if err != nil {
				t.Fatalf("upload: %v", err)
			}
			rc, err := r.Download(ctx, ref, int64(len(probe)))
			if err != nil {
				t.Fatalf("download: %v", err)
			}
			got, err := io.ReadAll(rc)
			rc.Close()
			if err != nil || !bytes.Equal(got, probe) {
				t.Fatalf("download differs (%d bytes, %v)", len(got), err)
			}
			if err := r.Delete(ctx, ref); err != nil {
				t.Fatalf("delete: %v", err)
			}
			t.Logf("ok in %v, max expiry %v", time.Since(start).Round(time.Millisecond), r.MaxExpiry())
		})
	}
}
