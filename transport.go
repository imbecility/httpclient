package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/imbecility/go-fake-useragent/useragent"
)

// tlsTransport implements http.RoundTripper using an underlying TLS client
// and dynamically injects generated user-agent headers.
type tlsTransport struct {
	inner tlsclient.HttpClient
	mu    sync.Mutex
	gen   *useragent.Generator
}

// RoundTrip executes a single HTTP transaction, converting the standard request
// to a TLS-client compatible request and injecting dynamic headers.
func (t *tlsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	fReq, err := fhttp.NewRequestWithContext(
		req.Context(), req.Method, req.URL.String(), req.Body,
	)
	if err != nil {
		return nil, fmt.Errorf("build fhttp request: %w", err)
	}
	t.mu.Lock()
	for k, v := range t.gen.GetHeaders(req.URL.String()) {
		fReq.Header.Set(k, v)
	}
	t.mu.Unlock()

	for k, vv := range req.Header {
		for _, v := range vv {
			fReq.Header.Add(k, v)
		}
	}
	fResp, err := t.inner.Do(fReq)
	if err != nil {
		return nil, err
	}

	netResp := &http.Response{
		Status:           fResp.Status,
		StatusCode:       fResp.StatusCode,
		Proto:            fResp.Proto,
		ProtoMajor:       fResp.ProtoMajor,
		ProtoMinor:       fResp.ProtoMinor,
		ContentLength:    fResp.ContentLength,
		Body:             fResp.Body,
		Header:           make(http.Header, len(fResp.Header)),
		Uncompressed:     fResp.Uncompressed,
		TransferEncoding: fResp.TransferEncoding,
		Request:          req,
	}
	for k, vv := range fResp.Header {
		netResp.Header[k] = vv
	}
	return netResp, nil
}

// RoundTrip executes an HTTP request with automatic retries based on the configured retry policy.
func (r *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	canRetry, err := prepareBodyForRetry(req, r.config.MaxBodyBuffer)
	if err != nil {
		return nil, err
	}

	maxAttempts := r.config.MaxAttempts
	if !canRetry {
		maxAttempts = 0
	}

	var resp *http.Response

	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if attempt > 0 {
			delay := r.backoff(attempt)
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-time.After(delay):
			}

			// req.GetBody is non-nil only when there is a body to restore
			// (prepareBodyForRetry guarantees this invariant).
			// GET and HEAD requests have no body — nothing to restore.
			if req.GetBody != nil {
				req.Body, err = req.GetBody()
				if err != nil {
					return nil, fmt.Errorf("retry: restore body: %w", err)
				}
			}
		}

		resp, err = r.inner.RoundTrip(req)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			continue
		}

		if !r.shouldRetry(resp.StatusCode) {
			return resp, nil
		}

		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}

	return resp, err
}
