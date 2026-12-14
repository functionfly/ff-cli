package runtime

import "fmt"

type ExecutorError struct {
	Code    string
	Message string
	Cause   error
	Fix     string
}

func (e *ExecutorError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *ExecutorError) Unwrap() error {
	return e.Cause
}
