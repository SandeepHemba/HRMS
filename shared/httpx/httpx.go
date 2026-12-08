// Package httpx defines the API error envelope, request metadata helpers and
// shared handler utilities.
package httpx

import (
	"errors"
	"strconv"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func init() {
	// Reject JSON bodies carrying fields the endpoint does not define (mass-assignment guard).
	binding.EnableDecoderDisallowUnknownFields = true
}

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

// Normalize converts any error (typed API error, domain error or unknown) into *Error.
func Normalize(err error) *Error {
	var he *Error
	if errors.As(err, &he) {
		return he
	}
	if de, ok := domerr.As(err); ok {
		return FromDomain(de)
	}
	return Internal(err)
}

// FromDomain maps a domain error to the identical API error the httpx constructors produce.
func FromDomain(de *domerr.Error) *Error {
	switch de.Kind {
	case domerr.KindValidation:
		e := Validation(de.Details)
		e.Cause = de.Cause
		return e
	case domerr.KindNotFound:
		return withCause(NotFound(de.Message), de.Cause)
	case domerr.KindConflict:
		return withCause(Conflict(de.Message), de.Cause)
	case domerr.KindForbidden:
		return withCause(Forbidden(de.Message), de.Cause)
	case domerr.KindBadRequest:
		return withCause(BadRequest(de.Message), de.Cause)
	case domerr.KindUnauthorized:
		return withCause(Unauthorized(de.Message), de.Cause)
	case domerr.KindUnavailable:
		return Unavailable(de.Message, de.Cause)
	case domerr.KindRateLimited:
		e := New(http.StatusTooManyRequests, CodeRateLimited, de.Message)
		e.Details = de.Details
		return withCause(e, de.Cause)
	case domerr.KindTOTPRequired:
		return withCause(New(http.StatusUnauthorized, CodeTOTPRequired, de.Message), de.Cause)
	default:
		return Internal(de.Cause)
	}
}

func withCause(e *Error, cause error) *Error { e.Cause = cause; return e }

// Fail writes the error envelope. Unknown errors become 500 with no detail leaked;
// the cause is logged with the request id.
func Fail(c *gin.Context, err error) {
	he := Normalize(err)
	rid := RequestID(c)
	if he.Status >= 500 {
		slog.ErrorContext(c.Request.Context(), "request failed", append([]any{"request_id", rid, "code", he.Code}, logAttrs(err)...)...)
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

// Pagination limits shared by every list endpoint.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// PageParams reads page and page_size from the query string. Missing values take the defaults
// (page 1, 20 rows); a size above MaxPageSize is capped; non-numeric, zero or negative values
// are rejected with 400.
func PageParams(c *gin.Context) (page, size int, err error) {
	page, size = 1, DefaultPageSize
	read := func(key string, dst *int, max int) error {
		raw := c.Query(key)
		if raw == "" {
			return nil
		}
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 {
			return BadRequest(key + " must be a positive whole number")
		}
		if n > max {
			n = max
		}
		*dst = n
		return nil
	}
	if err = read("page", &page, 1_000_000); err != nil {
		return
	}
	err = read("page_size", &size, MaxPageSize)
	return
}

// logAttrs describes err for the log without echoing user-submitted values. A PostgreSQL error is
// reduced to its SQLSTATE code, constraint, table and column: the message and DETAIL text of a
// unique or check violation quote the offending value (an email, a mobile number) and are dropped.
func logAttrs(err error) []any {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return []any{"pg_code", pg.Code, "pg_constraint", pg.ConstraintName, "pg_table", pg.TableName, "pg_column", pg.ColumnName, "error", "database error"}
	}
	return []any{"error", err}
}
