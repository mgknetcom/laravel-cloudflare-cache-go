package cloudflarecache

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidTarget matches every *InvalidTargetError: a URL, tag, host or prefix
	// that Cloudflare would refuse. It is returned before any request is sent.
	ErrInvalidTarget = errors.New("cloudflarecache: invalid purge target")
	// ErrNotConfigured is returned by requests while the zone ID or the API token is missing.
	ErrNotConfigured = errors.New("cloudflarecache: not configured: set CLOUDFLARE_CACHE_ZONE_ID and CLOUDFLARE_CACHE_API_TOKEN")
	// ErrAPI matches every *APIError.
	ErrAPI = errors.New("cloudflarecache: Cloudflare API request failed")
	// ErrUnreachable matches every *UnreachableError.
	ErrUnreachable = errors.New("cloudflarecache: Cloudflare API could not be reached")
)

// InvalidTargetError is a purge value that Cloudflare would refuse.
type InvalidTargetError struct {
	// Kind is "URL", "tag", "host" or "prefix".
	Kind   string
	Value  string
	Reason string
}

func (e *InvalidTargetError) Error() string {
	return fmt.Sprintf("cloudflarecache: invalid %s %q: %s", e.Kind, e.Value, e.Reason)
}

// Is reports whether target is ErrInvalidTarget.
func (e *InvalidTargetError) Is(target error) bool { return target == ErrInvalidTarget }

// APIError is an answer of the Cloudflare API with a failed status or "success": false.
// Its message holds Cloudflare's error codes and messages, never the API token.
type APIError struct {
	// Status is the HTTP status code.
	Status int
	// Errors are the errors Cloudflare sent, with the token scrubbed.
	Errors []Message
	msg    string
}

func newAPIError(status int, errs []Message, secret string) *APIError {
	clean := make([]Message, len(errs))
	parts := make([]string, len(errs))
	for i, e := range errs {
		clean[i] = Message{Code: e.Code, Message: redact(e.Message, secret)}
		parts[i] = fmt.Sprintf("[%d] %s", clean[i].Code, clean[i].Message)
	}
	details := "no error details in the answer"
	if len(parts) > 0 {
		details = strings.Join(parts, "; ")
	}

	return &APIError{
		Status: status,
		Errors: clean,
		msg:    redact(fmt.Sprintf("cloudflarecache: Cloudflare API request failed (HTTP %d): %s", status, details), secret),
	}
}

func (e *APIError) Error() string { return e.msg }

// Is reports whether target is ErrAPI.
func (e *APIError) Is(target error) bool { return target == ErrAPI }

// Codes returns the Cloudflare error codes in the order they were sent.
func (e *APIError) Codes() []int {
	codes := make([]int, len(e.Errors))
	for i, m := range e.Errors {
		codes[i] = m.Code
	}

	return codes
}

// HasCode reports whether Cloudflare sent the error code.
func (e *APIError) HasCode(code int) bool {
	for _, m := range e.Errors {
		if m.Code == code {
			return true
		}
	}

	return false
}

// UnreachableError is a request that got no answer: a connection error, a timeout or
// a canceled context. The transport error is not kept, because it may hold parts of
// the request: only its scrubbed text is in Reason. When the cause was a canceled or
// expired context, Unwrap returns context.Canceled or context.DeadlineExceeded.
type UnreachableError struct {
	// Reason is the scrubbed text of the transport error.
	Reason string
	err    error
}

func (e *UnreachableError) Error() string {
	return "cloudflarecache: Cloudflare API could not be reached: " + e.Reason
}

// Is reports whether target is ErrUnreachable.
func (e *UnreachableError) Is(target error) bool { return target == ErrUnreachable }

// Unwrap returns context.Canceled or context.DeadlineExceeded when the context ended, or nil.
func (e *UnreachableError) Unwrap() error { return e.err }

func redact(text, secret string) string {
	if secret == "" {
		return text
	}

	return strings.ReplaceAll(text, secret, "[redacted]")
}
