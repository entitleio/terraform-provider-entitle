package client

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const (
	// DefaultRequestTimeout is the per-request HTTP timeout.
	DefaultRequestTimeout = 30 * time.Second

	// DefaultRetryMaxAttempts is the default number of attempts per request,
	// including the first one.
	DefaultRetryMaxAttempts = 10

	// DefaultRetryBudget is the default cap on the total wall-clock time of a
	// request, including all attempts and the waits between them.
	// http.Client.Timeout only bounds each attempt.
	DefaultRetryBudget = 10 * time.Minute

	defaultMaxAttempts = DefaultRetryMaxAttempts
	defaultBaseBackoff = 2 * time.Second
	defaultMaxBackoff  = 64 * time.Second

	// transportError is used as a status sentinel when no HTTP response was
	// received (network/transport failure).
	transportError = 0

	// maxBodyDrainBytes limits how much of a retryable response body is read
	// before closing, to avoid consuming unbounded memory on large error pages.
	maxBodyDrainBytes = 1 << 20
)

// RetryConfig sets how persistently a request is retried.
type RetryConfig struct {
	// MaxAttempts is the number of attempts per request, including the first.
	MaxAttempts int
	// Budget caps the total time of a request, including attempts and waits.
	Budget time.Duration
	// BaseBackoff is the first wait without Retry-After; it doubles up to
	// 64s. Zero means 2s. Not exposed in the provider (used by tests).
	BaseBackoff time.Duration
}

// DefaultRetryConfig returns the retry configuration used when the provider
// does not override it.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{MaxAttempts: DefaultRetryMaxAttempts, Budget: DefaultRetryBudget}
}

type idempotentKey struct{}

// WithIdempotent marks requests made with ctx as safe to repeat, so they are
// retried on 502/503/504 and transport errors like idempotent methods.
//
// Use it only for requests that set values, where applying the same request
// twice has the same result as applying it once, such as bulk updates. A
// request that increments a value or appends without de-duplicating must not
// be marked: the server may have processed it before the error was returned.
func WithIdempotent(ctx context.Context) context.Context {
	return context.WithValue(ctx, idempotentKey{}, true)
}

// isRetryable reports whether the request should be retried.
//
// 429 is safe on any request — the server rejected before processing.
// 502/503/504 and transport errors are only safe on idempotent methods and on
// requests marked with WithIdempotent, since the backend may have already
// processed the request.
func isRetryable(req *http.Request, status int) bool {
	switch status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, transportError:
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodOptions:
			return true
		}
		idempotent, _ := req.Context().Value(idempotentKey{}).(bool)
		return idempotent
	}
	return false
}

// sleepWithContext waits for d, returning early with ctx.Err() if the context
// is canceled. Uses time.NewTimer to avoid leaking the timer on early return.
func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// cancelOnCloseBody wraps a response body and calls cancel when the body is
// closed. This transfers ownership of a context's cancel function from Do to
// the caller, so the context stays alive while the caller reads the body.
type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnCloseBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// RetryDoer wraps an HttpRequestDoer with retry logic for 429, 502, 503 and
// 504 responses, honouring the Retry-After header and falling back to exponential
// backoff. Transport errors are retried on idempotent methods.
//
// Waits are jittered so that the parallel requests of a plan, all throttled at
// the same moment, do not retry in lockstep and get throttled again together.
type RetryDoer struct {
	wrapped     HttpRequestDoer
	maxAttempts int           // 0 means DefaultRetryMaxAttempts
	budget      time.Duration // 0 means DefaultRetryBudget
	baseBackoff time.Duration
	maxBackoff  time.Duration
	// random returns a value in [0, 1) for jitter; nil disables jitter (tests).
	random func() float64
}

// NewRetryDoer wraps wrapped with retries configured by cfg. Zero fields of
// cfg fall back to the defaults.
func NewRetryDoer(wrapped HttpRequestDoer, cfg RetryConfig) *RetryDoer {
	base := cfg.BaseBackoff
	if base <= 0 {
		base = defaultBaseBackoff
	}
	return &RetryDoer{
		wrapped:     wrapped,
		maxAttempts: cfg.MaxAttempts,
		budget:      cfg.Budget,
		baseBackoff: base,
		maxBackoff:  max(defaultMaxBackoff, base),
		random:      rand.Float64,
	}
}

func (r *RetryDoer) attempts() int {
	if r.maxAttempts > 0 {
		return r.maxAttempts
	}
	return DefaultRetryMaxAttempts
}

func (r *RetryDoer) retryBudget() time.Duration {
	if r.budget > 0 {
		return r.budget
	}
	return DefaultRetryBudget
}

// jitterBackoff spreads a computed backoff over [d/2, d) ("equal jitter"):
// waits keep growing, but parallel clients no longer retry at the same instant.
func (r *RetryDoer) jitterBackoff(d time.Duration) time.Duration {
	if r.random == nil || d <= 0 {
		return d
	}
	return d/2 + time.Duration(r.random()*float64(d/2))
}

// jitterServerDelay adds up to 25% to a server-requested delay (Retry-After).
// It never waits less than the server asked for.
func (r *RetryDoer) jitterServerDelay(d time.Duration) time.Duration {
	if r.random == nil || d <= 0 {
		return d
	}
	return d + time.Duration(r.random()*float64(d/4))
}

// fitsBudget reports whether waiting d still leaves time for another attempt.
func fitsBudget(ctx context.Context, d time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Until(deadline) > d
}

// Do executes the request with retry logic. It calls req.WithContext internally,
// creating a shallow copy — req.Body is mutated on the copy, not the caller's
// original. Do is not safe to call twice with the same *http.Request; the
// generated client always builds a fresh one, so this is fine in practice.
func (r *RetryDoer) Do(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), r.retryBudget())
	// cancelOwned tracks whether this function still owns cancel. On success
	// paths, ownership is transferred to the response body so the context
	// stays alive while the caller reads it; the defer only fires on errors.
	cancelOwned := true
	defer func() {
		if cancelOwned {
			cancel()
		}
	}()
	req = req.WithContext(ctx)

	maxAttempts := r.attempts()
	backoff := r.baseBackoff

	withCancel := func(resp *http.Response) *http.Response {
		cancelOwned = false
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
		return resp
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, fmt.Errorf("entitle retry: resetting request body for attempt %d: %w", attempt, err)
			}
			req.Body = body
		}

		resp, err := r.wrapped.Do(req)
		if err != nil {
			if attempt < maxAttempts-1 && isRetryable(req, transportError) {
				sleep := r.jitterBackoff(backoff)
				if !fitsBudget(ctx, sleep) {
					tflog.Debug(ctx, "entitle retry: retry budget exhausted, giving up",
						map[string]any{"attempt": attempt + 1, "method": req.Method, "error": err.Error()})
					return nil, err
				}
				tflog.Debug(ctx, "entitle retry: transport error, will retry",
					map[string]any{"attempt": attempt + 1, "method": req.Method, "error": err.Error(), "sleep": sleep.String()})
				if sleepErr := sleepWithContext(ctx, sleep); sleepErr != nil {
					return nil, sleepErr
				}
				backoff = min(backoff*2, r.maxBackoff)
				continue
			}
			return nil, err
		}

		if !isRetryable(req, resp.StatusCode) {
			return withCancel(resp), nil
		}

		if attempt == maxAttempts-1 {
			return withCancel(resp), nil
		}

		// An unrewindable body means we can't safely retry — return the response
		// as-is with the body still open for the caller to read.
		if req.Body != nil && req.GetBody == nil {
			return withCancel(resp), nil
		}

		sleep, fromServer := r.retryAfter(ctx, resp)
		if fromServer {
			sleep = r.jitterServerDelay(sleep)
		} else {
			sleep = r.jitterBackoff(backoff)
		}

		// Waiting past the budget would only end in a context error; return the
		// real response (e.g. the 429) so the caller reports it.
		if !fitsBudget(ctx, sleep) {
			tflog.Debug(ctx, "entitle retry: retry budget exhausted, returning last response",
				map[string]any{"attempt": attempt + 1, "method": req.Method, "url": req.URL.String(), "status": resp.StatusCode})
			return withCancel(resp), nil
		}

		tflog.Debug(ctx, "entitle retry: retryable response, will retry",
			map[string]any{"attempt": attempt + 1, "method": req.Method, "url": req.URL.String(), "status": resp.StatusCode, "sleep": sleep.String()})

		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyDrainBytes))
		_ = resp.Body.Close()

		if sleepErr := sleepWithContext(ctx, sleep); sleepErr != nil {
			return nil, sleepErr
		}

		backoff = min(backoff*2, r.maxBackoff)
	}

	return nil, fmt.Errorf("entitle retry: Do: fell through retry loop — this is a bug")
}

// retryAfterDuration parses the Retry-After header and returns the sleep
// duration requested by the server. Falls back to backoff if the header is
// absent or unparseable. It does not add jitter.
func (r *RetryDoer) retryAfterDuration(ctx context.Context, resp *http.Response, backoff time.Duration) time.Duration {
	if d, ok := r.retryAfter(ctx, resp); ok {
		return d
	}
	return backoff
}

// retryAfter returns the delay requested by the Retry-After header and whether
// the header held a usable value. The delay is not capped: retrying earlier
// than the server asked only earns another 429 and wastes an attempt. A delay
// that does not fit in the remaining retry budget makes Do return the response
// instead of waiting (see fitsBudget).
func (r *RetryDoer) retryAfter(ctx context.Context, resp *http.Response) (time.Duration, bool) {
	ra := resp.Header.Get("Retry-After")
	if ra == "" {
		return 0, false
	}

	// delta-seconds form
	if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, true
	}

	// HTTP-date form
	if t, err := http.ParseTime(ra); err == nil {
		if d := time.Until(t); d > 0 {
			return d, true
		}
		tflog.Debug(ctx, "entitle retry: Retry-After date is in the past, possible clock skew",
			map[string]any{"retry_after": ra})
	}

	return 0, false
}
