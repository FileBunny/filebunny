package storage

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
)

// field is a text field of a multipart form.
type field struct{ name, value string }

// formBody streams a multipart form: the text fields, then one file part
// with size bytes from r. It returns the body, its exact length and the
// Content-Type, so the request carries a Content-Length (some services
// refuse chunked uploads).
func formBody(fields []field, fileField, fileName string, r io.Reader, size int64) (io.Reader, int64, string, error) {
	var head bytes.Buffer
	mw := multipart.NewWriter(&head)
	for _, f := range fields {
		if err := mw.WriteField(f.name, f.value); err != nil {
			return nil, 0, "", err
		}
	}
	if _, err := mw.CreateFormFile(fileField, fileName); err != nil {
		return nil, 0, "", err
	}
	prefix := bytes.Clone(head.Bytes())
	head.Reset()
	if err := mw.Close(); err != nil {
		return nil, 0, "", err
	}
	body := io.MultiReader(bytes.NewReader(prefix), io.LimitReader(r, size), &head)
	return body, int64(len(prefix)) + size + int64(head.Len()), mw.FormDataContentType(), nil
}

// blobReply checks a download response: 404 is ErrNotFound; any other
// status but 200, a web page or a known wrong length is ErrUnavailable.
// Otherwise it returns the body, which fails unless it is exactly size
// bytes. The body is closed on every error.
func blobReply(resp *http.Response, size int64) (io.ReadCloser, error) {
	switch {
	case resp.StatusCode == http.StatusNotFound:
		drain(resp.Body)
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		drain(resp.Body)
		return nil, fmt.Errorf("%w: download status %d", ErrUnavailable, resp.StatusCode)
	case isHTML(resp.Header.Get("Content-Type")):
		drain(resp.Body)
		return nil, fmt.Errorf("%w: got a web page instead of the file", ErrUnavailable)
	case resp.ContentLength >= 0 && resp.ContentLength != size:
		drain(resp.Body)
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, errSize)
	}
	return &exactReader{r: resp.Body, left: size}, nil
}
