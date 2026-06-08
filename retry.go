package httpclient

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

// DefaultMaxBodyBuffer is the default maximum body size that will be buffered
// in memory to enable retries (4 MiB).
const DefaultMaxBodyBuffer int64 = 4 * 1024 * 1024

// RetryConfig defines the policy for retrying failed HTTP requests.
type RetryConfig struct {
	// MaxAttempts is the maximum number of attempts (0 = no retry).
	MaxAttempts int
	// BaseDelay is the initial delay between attempts.
	BaseDelay time.Duration
	// MaxDelay is the delay ceiling.
	MaxDelay time.Duration
	// RetryOnCodes lists response status codes that trigger a retry.
	RetryOnCodes []int
	// MaxBodyBuffer is the maximum number of bytes buffered in memory to make
	// a non-seekable request body replayable.
	//   0 -> use DefaultMaxBodyBuffer
	//  -1 -> disable buffering entirely; requests with non-seekable bodies
	//         will be attempted only once.
	MaxBodyBuffer int64
}

// DefaultRetryConfig provides a sensible default configuration for request retries.
var DefaultRetryConfig = RetryConfig{
	MaxAttempts:   3,
	BaseDelay:     300 * time.Millisecond,
	MaxDelay:      5 * time.Second,
	RetryOnCodes:  []int{429, 500, 502, 503, 504},
	MaxBodyBuffer: 0, // resolved to DefaultMaxBodyBuffer at runtime
}

// retryTransport wraps an existing http.RoundTripper to inject exponential backoff retry logic.
type retryTransport struct {
	inner  http.RoundTripper
	config RetryConfig
}

// backoff calculates the delay duration for a given retry attempt using exponential backoff.
func (r *retryTransport) backoff(attempt int) time.Duration {
	delay := float64(r.config.BaseDelay) * math.Pow(2, float64(attempt-1))
	if d := time.Duration(delay); d > r.config.MaxDelay {
		return r.config.MaxDelay
	}
	return time.Duration(delay)
}

// shouldRetry reports whether the given HTTP status code warrants a retry attempt.
func (r *retryTransport) shouldRetry(code int) bool {
	for _, c := range r.config.RetryOnCodes {
		if c == code {
			return true
		}
	}
	return false
}

// prepareBodyForRetry attempts to make req.Body replayable for retries.
// It modifies req.Body and req.GetBody in place.
//
// Note on io.ReadSeeker: stdlib (http.NewRequest) already sets GetBody for safe
// seekable types (*bytes.Reader, *strings.Reader). Any remaining io.ReadSeeker
// without GetBody (e.g. *os.File) is intentionally NOT handled via Seek, because
// the transport closes req.Body after each attempt — making subsequent Seek calls
// on a closed resource fail. Such bodies are handled by the buffer strategy below.
//
// Strategy 1 — ContentLength guard: if the declared size already exceeds the
// buffer limit, skip reading entirely and allow a single attempt.
//
// Strategy 2 — Dynamic buffer: read up to maxBufSize+1 bytes via io.LimitReader.
// The buffer grows dynamically to the actual body size (not maxBufSize upfront).
// The extra byte acts as a sentinel to detect overflow without knowing the total size.
//
// Strategy 3 — Reconstruct: if the body exceeds the limit, the already-read
// prefix is stitched back via io.MultiReader so the single attempt receives
// a complete body without data loss.
func prepareBodyForRetry(req *http.Request, maxBufSize int64) (canRetry bool, err error) {
	// Fast path: no body or caller already provided a replay factory.
	if req.Body == nil || req.GetBody != nil {
		return true, nil
	}

	if maxBufSize < 0 {
		// Buffering explicitly disabled — single attempt, body untouched.
		return false, nil
	}
	if maxBufSize == 0 {
		maxBufSize = DefaultMaxBodyBuffer
	}

	// Strategy 1: if Content-Length is known and already exceeds the limit,
	// skip probing entirely. The body is left intact for the single attempt.
	if req.ContentLength > maxBufSize {
		return false, nil
	}

	// Strategy 2 / 3: probe the stream with a dynamic buffer.
	// io.LimitReader caps reads at maxBufSize+1; io.ReadAll allocates only
	// what is actually read — a 1 KB body costs ~1 KB, not maxBufSize.
	buf, readErr := io.ReadAll(io.LimitReader(req.Body, maxBufSize+1))
	if readErr != nil {
		_ = req.Body.Close()
		return false, fmt.Errorf("retry: buffer body: %w", readErr)
	}

	if int64(len(buf)) > maxBufSize {
		// Strategy 3: body exceeds the limit.
		// The LimitReader consumed exactly maxBufSize+1 bytes; the original
		// stream may still have data. Reconstruct a unified reader so the
		// single attempt receives a complete, untruncated body.
		remainder := req.Body // open, positioned after the probe window
		req.Body = struct {
			io.Reader
			io.Closer
		}{
			Reader: io.MultiReader(bytes.NewReader(buf), remainder),
			Closer: remainder, // Close() drains/closes the original source.
		}
		return false, nil
	}

	// Strategy 2: body fits — install a replay factory.
	_ = req.Body.Close()
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(buf)), nil
	}
	req.Body, _ = req.GetBody()
	return true, nil
}
