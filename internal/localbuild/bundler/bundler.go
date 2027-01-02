package bundler

import (
	"context"
	"fmt"
)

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

type Bundler interface {
	Build(ctx context.Context, srcDir, entryFile string) ([]byte, error)
	Validate(source []byte) error
}
