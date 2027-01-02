package localbuild

import "fmt"

type Error struct {
	Code    string
	Message string
	Cause   error
	Fix     string
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

type UserError struct {
	Cause  string
	Detail string
	Fix    string
}

func (e *UserError) Error() string {
	return fmt.Sprintf("Error: %s\nCause: %s\nFix: %s", e.Cause, e.Detail, e.Fix)
}
