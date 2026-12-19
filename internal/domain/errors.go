package domain

import "errors"

var (
	ErrNotFound      = errors.New("resource not found")
	ErrForbidden     = errors.New("insufficient permissions")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrInvalidInput  = errors.New("invalid input")
	ErrInvalidPath   = errors.New("invalid storage path")
	ErrQuotaExceeded = errors.New("storage quota exceeded")
)
