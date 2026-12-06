// Package uitext supplies desktop translations for errors that are also sent to the CLI or IPC.
package uitext

import "errors"

type localizedError struct {
	error
	text func() string
}

func (e *localizedError) Unwrap() error         { return e.error }
func (e *localizedError) LocalizedText() string { return e.text() }

// WithText keeps Error and the wrapped error chain available to protocol callers.
func WithText(err error, text func() string) error {
	return &localizedError{err, text}
}

// Error returns a desktop description in the current language, or the
// underlying description for errors supplied by the OS or other libraries.
func Error(err error) string {
	if err == nil {
		return ""
	}
	var localized interface{ LocalizedText() string }
	if errors.As(err, &localized) {
		return localized.LocalizedText()
	}
	return err.Error()
}
