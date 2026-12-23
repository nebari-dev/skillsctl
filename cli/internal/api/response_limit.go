package api

import (
	"fmt"
	"io"
	"net/http"

	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

const (
	// A decoded message can take hundreds of times its size in memory, so
	// everything except skill content gets a much lower limit.
	maxMetadataBytes = 4 << 20
	// The extra room is for the rest of the message around the content.
	maxContentBytes = skillpkg.MaxDownloadBytes + 1<<20
)

// limitedTransport stops reading a response that is too large. Connect's own
// WithReadMaxBytes does not cover error responses.
//
// The limit belongs to the client that makes the call. A registry can redirect
// any call to any URL, so the URL must not decide it.
type limitedTransport struct {
	base    http.RoundTripper
	content bool // responses hold skill content
}

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	limit := int64(maxMetadataBytes)
	if t.content && resp.StatusCode == http.StatusOK {
		limit = maxContentBytes
	}
	resp.Body = &limitedBody{ReadCloser: resp.Body, limit: limit, left: limit}
	return resp, nil
}

type limitedBody struct {
	io.ReadCloser
	limit, left int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, fmt.Errorf("the registry sent more than %d bytes", b.limit)
	}
	// Read one byte more than allowed, to tell a full body from a larger one.
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n - 1, fmt.Errorf("the registry sent more than %d bytes", b.limit)
	}
	return n, err
}
