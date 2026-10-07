package review

import "fmt"

// ErrorCode is a stable API error code. Transport maps the code; callers
// match it with errors.As, not by parsing the error string.
type ErrorCode string

const (
	// CodeUnsupportedSchema means schemaVersion uses a major this package rejects.
	CodeUnsupportedSchema ErrorCode = "UNSUPPORTED_SCHEMA"
	// CodeInvalidInput means the JSON document is not a valid contract value.
	CodeInvalidInput ErrorCode = "INVALID_INPUT"
)

// Error is a versioned domain error. Code is the public contract.
type Error struct {
	Code ErrorCode
	err  error
}

// Error returns the code and the wrapped cause.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.err == nil {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.err.Error())
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.err }
