package bundler

import (
	"context"
	"fmt"
)

type BundlerError struct {
	Code    string
	Message string
	Cause   error
	Fix     string
}

func (e *BundlerError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *BundlerError) Unwrap() error {
	return e.Cause
}

type Bundler interface {
	Build(ctx context.Context, srcDir, entryFile string) ([]byte, error)
	Validate(source []byte) error
}
