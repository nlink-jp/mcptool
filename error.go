package mcptool

import "fmt"

// Error is a tool failure, answered as an isError result whose one text block
// is this JSON (design §2.4; organization ADR-030 §2: tool failures stay tool
// results). Each server keeps its own list of codes.
type Error struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	Retryable bool           `json:"retryable,omitempty"`
}

// The codes this module answers with itself.
const (
	CodeInvalidArguments = "invalid_arguments" // an unknown argument name, a wrong type, or a handler's own argument check
	CodeMissingArgument  = "missing_argument"  // a required argument absent or null
	CodeInternal         = "internal_error"    // a plain Go error, or a result that cannot be encoded
)

// NewError returns an Error with the code and message.
func NewError(code, message string) *Error { return &Error{Code: code, Message: message} }

// Errorf returns an Error whose message is formatted.
func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Error is "code: message", or the code alone when there is no message.
func (e *Error) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// Is reports whether target is an *Error with the same code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// With returns a copy whose details hold key as well.
func (e *Error) With(key string, value any) *Error {
	cp := *e
	cp.Details = make(map[string]any, len(e.Details)+1)
	for k, v := range e.Details {
		cp.Details[k] = v
	}
	cp.Details[key] = value
	return &cp
}

// WithDetails returns a copy whose details are d.
func (e *Error) WithDetails(d map[string]any) *Error {
	cp := *e
	cp.Details = d
	return &cp
}

// AsRetryable returns a copy marked retryable.
func (e *Error) AsRetryable() *Error {
	cp := *e
	cp.Retryable = true
	return &cp
}
