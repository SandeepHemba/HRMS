// Package domerr defines transport-agnostic business errors. Domain packages return
// these instead of HTTP errors so they stay free of web-framework dependencies; the
// httpx package converts them to the API error envelope (same status, code, message
// and details as the equivalent httpx constructors).
package domerr

import "errors"

// Kind classifies a business failure.
type Kind int

const (
	KindValidation Kind = iota + 1
	KindNotFound
	KindConflict
	KindForbidden
	KindBadRequest
	KindInternal
	KindUnauthorized
	KindUnavailable
	KindRateLimited
	KindTOTPRequired
)

// Error is a typed business error.
type Error struct {
	Kind    Kind
	Message string
	Details map[string]string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// Is matches on Kind so callers can write errors.Is(err, domerr.ErrConflict).
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Message == "" && t.Kind == e.Kind
}

// Sentinels for kind matching with errors.Is.
var (
	ErrValidation   = &Error{Kind: KindValidation}
	ErrNotFound     = &Error{Kind: KindNotFound}
	ErrConflict     = &Error{Kind: KindConflict}
	ErrForbidden    = &Error{Kind: KindForbidden}
	ErrBadRequest   = &Error{Kind: KindBadRequest}
	ErrUnauthorized = &Error{Kind: KindUnauthorized}
	ErrUnavailable  = &Error{Kind: KindUnavailable}
	ErrRateLimited  = &Error{Kind: KindRateLimited}
)

func Validation(details map[string]string) *Error {
	return &Error{Kind: KindValidation, Message: "validation failed", Details: details}
}
func NotFound(msg string) *Error     { return &Error{Kind: KindNotFound, Message: msg} }
func Conflict(msg string) *Error     { return &Error{Kind: KindConflict, Message: msg} }
func Forbidden(msg string) *Error    { return &Error{Kind: KindForbidden, Message: msg} }
func BadRequest(msg string) *Error   { return &Error{Kind: KindBadRequest, Message: msg} }
func Unauthorized(msg string) *Error { return &Error{Kind: KindUnauthorized, Message: msg} }
func Unavailable(msg string, cause error) *Error {
	return &Error{Kind: KindUnavailable, Message: msg, Cause: cause}
}

// RateLimited reports throttling; details may carry "retry_after" seconds.
func RateLimited(msg string, details map[string]string) *Error {
	return &Error{Kind: KindRateLimited, Message: msg, Details: details}
}

// TOTPRequired asks the client for a second-factor code.
func TOTPRequired(msg string) *Error { return &Error{Kind: KindTOTPRequired, Message: msg} }

func Internal(cause error) *Error {
	return &Error{Kind: KindInternal, Message: "an internal error occurred", Cause: cause}
}

// As extracts a domain error from err's chain.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
