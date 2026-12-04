// Package httpx defines the API error envelope, request metadata helpers and
// shared handler utilities.
package httpx

import (
	"errors"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type Code string

const (
	CodeBadRequest    Code = "BAD_REQUEST"
	CodeValidation    Code = "VALIDATION_FAILED"
	CodeUnauthorized  Code = "UNAUTHORIZED"
	CodeForbidden     Code = "FORBIDDEN"
	CodeNotFound      Code = "NOT_FOUND"
	CodeConflict      Code = "CONFLICT"
	CodeRateLimited   Code = "RATE_LIMITED"
	CodeTooLarge      Code = "PAYLOAD_TOO_LARGE"
	CodeUnsupported   Code = "UNSUPPORTED_MEDIA_TYPE"
	CodeInternal      Code = "INTERNAL_ERROR"
	CodeUnavailable   Code = "SERVICE_UNAVAILABLE"
	CodeTOTPRequired  Code = "TOTP_REQUIRED"
	CodeTOTPSetup     Code = "TOTP_SETUP_REQUIRED"
	CodeAccountLocked Code = "ACCOUNT_LOCKED"
	CodePwChange      Code = "PASSWORD_CHANGE_REQUIRED"
)

// Error is the typed application error carried up from services to handlers.
type Error struct {
	Status  int
	Code    Code
	Message string
	Details map[string]string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.Cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}
func (e *Error) Unwrap() error { return e.Cause }

func New(status int, code Code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}
func BadRequest(msg string) *Error   { return New(http.StatusBadRequest, CodeBadRequest, msg) }
func Unauthorized(msg string) *Error { return New(http.StatusUnauthorized, CodeUnauthorized, msg) }
func Forbidden(msg string) *Error    { return New(http.StatusForbidden, CodeForbidden, msg) }
func NotFound(msg string) *Error     { return New(http.StatusNotFound, CodeNotFound, msg) }
func Conflict(msg string) *Error     { return New(http.StatusConflict, CodeConflict, msg) }
func Unavailable(msg string, cause error) *Error {
	e := New(http.StatusServiceUnavailable, CodeUnavailable, msg)
	e.Cause = cause
	return e
}
func Internal(cause error) *Error {
	e := New(http.StatusInternalServerError, CodeInternal, "an internal error occurred")
	e.Cause = cause
	return e
}
func Validation(details map[string]string) *Error {
	e := New(http.StatusUnprocessableEntity, CodeValidation, "validation failed")
	e.Details = details
	return e
}

type envelope struct {
	Error body `json:"error"`
}
type body struct {
	Code      Code              `json:"code"`
	Message   string            `json:"message"`
	Details   map[string]string `json:"details,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
}

// Fail writes the error envelope. Unknown errors become 500 with no detail leaked;
// the cause is logged with the request id.
func Fail(c *gin.Context, err error) {
	var he *Error
	if !errors.As(err, &he) {
		he = Internal(err)
	}
	rid := RequestID(c)
	if he.Status >= 500 {
		slog.ErrorContext(c.Request.Context(), "request failed", "request_id", rid, "code", he.Code, "error", err)
	}
	c.AbortWithStatusJSON(he.Status, envelope{Error: body{Code: he.Code, Message: he.Message, Details: he.Details, RequestID: rid}})
}

// Bind decodes and validates JSON into dst, mapping validator errors to field messages.
func Bind(c *gin.Context, dst any) error {
	if err := c.ShouldBindJSON(dst); err != nil {
		return bindError(err)
	}
	return nil
}

// BindForm decodes and validates multipart/form fields into dst.
func BindForm(c *gin.Context, dst any) error {
	if err := c.ShouldBind(dst); err != nil {
		return bindError(err)
	}
	return nil
}

func bindError(err error) error {
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		d := make(map[string]string, len(ve))
		for _, fe := range ve {
			d[fe.Field()] = fe.Tag()
			if fe.Param() != "" {
				d[fe.Field()] += "=" + fe.Param()
			}
		}
		return Validation(d)
	}
	return BadRequest("malformed request body")
}

const (
	requestIDKey = "request_id"
	claimsKey    = "auth_claims"
)

func RequestID(c *gin.Context) string { return c.GetString(requestIDKey) }
func SetRequestID(c *gin.Context, id string) {
	c.Set(requestIDKey, id)
}

// ClientIP returns the (trusted-proxy-aware) client address.
func ClientIP(c *gin.Context) *netip.Addr {
	a, err := netip.ParseAddr(c.ClientIP())
	if err != nil {
		return nil
	}
	return &a
}

func ClaimsKey() string { return claimsKey }
