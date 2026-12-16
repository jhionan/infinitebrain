// Package apperr defines typed domain errors mapped cleanly to Connect/HTTP codes.
package apperr

import (
	"errors"
	"fmt"

	connect "connectrpc.com/connect/v2"
)

// Kind identifies a stable domain error category.
type Kind string

// Supported domain error kinds.
const (
	KindValidation         Kind = "VALIDATION_ERROR"
	KindNotFound           Kind = "NOT_FOUND"
	KindConflict           Kind = "CONFLICT"
	KindUnauthorized       Kind = "UNAUTHORIZED"
	KindForbidden          Kind = "FORBIDDEN"
	KindPreconditionFailed Kind = "PRECONDITION_FAILED"
	KindBudgetExceeded     Kind = "BUDGET_EXCEEDED"
	KindInternal           Kind = "INTERNAL_ERROR"
)

// DomainError carries a stable error kind, user-safe message, and optional wrapped cause.
type DomainError struct {
	Kind    Kind
	Message string
	Err     error
}

// Error implements the error interface.
func (e *DomainError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Kind, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

// Unwrap returns the underlying wrapped cause.
func (e *DomainError) Unwrap() error {
	return e.Err
}

// Is enables errors.Is matching against sentinel DomainErrors by Kind.
func (e *DomainError) Is(target error) bool {
	var other *DomainError
	if errors.As(target, &other) {
		return e.Kind == other.Kind
	}
	return false
}

// Wrap returns a copy of the sentinel error wrapping cause.
func (e *DomainError) Wrap(cause error) *DomainError {
	return &DomainError{Kind: e.Kind, Message: e.Message, Err: cause}
}

// WithMessage returns a copy of the sentinel error with a custom message.
func (e *DomainError) WithMessage(msg string) *DomainError {
	return &DomainError{Kind: e.Kind, Message: msg, Err: e.Err}
}

// Sentinel domain errors.
var (
	ErrValidation         = &DomainError{Kind: KindValidation, Message: "validation failed"}
	ErrNotFound           = &DomainError{Kind: KindNotFound, Message: "resource not found"}
	ErrConflict           = &DomainError{Kind: KindConflict, Message: "resource conflict"}
	ErrUnauthorized       = &DomainError{Kind: KindUnauthorized, Message: "authentication required"}
	ErrForbidden          = &DomainError{Kind: KindForbidden, Message: "permission denied"}
	ErrPreconditionFailed = &DomainError{Kind: KindPreconditionFailed, Message: "precondition failed"}
	ErrBudgetExceeded     = &DomainError{Kind: KindBudgetExceeded, Message: "budget exceeded"}
	ErrInternal           = &DomainError{Kind: KindInternal, Message: "internal error"}
)

// ToConnectError converts any error into a Connect RPC error with an appropriate status code.
func ToConnectError(err error) *connect.Error {
	var domErr *DomainError
	if !errors.As(err, &domErr) {
		return connect.NewError(connect.CodeInternal, "internal error")
	}

	return connect.NewError(kindToConnectCode(domErr.Kind), domErr.Message)
}

func kindToConnectCode(kind Kind) connect.Code {
	switch kind {
	case KindValidation:
		return connect.CodeInvalidArgument
	case KindNotFound:
		return connect.CodeNotFound
	case KindConflict:
		return connect.CodeAlreadyExists
	case KindUnauthorized:
		return connect.CodeUnauthenticated
	case KindForbidden:
		return connect.CodePermissionDenied
	case KindPreconditionFailed:
		return connect.CodeFailedPrecondition
	case KindBudgetExceeded:
		return connect.CodeResourceExhausted
	case KindInternal:
		return connect.CodeInternal
	}
	return connect.CodeInternal
}
