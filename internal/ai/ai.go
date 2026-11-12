// Package ai defines optional assistants (field extraction, voice dictation).
// They are off by default; a provider can be plugged in server-side later
// without exposing any key to the browser.
package ai

import (
	"context"
	"errors"
	"io"
)

var ErrDisabled = errors.New("ai is not configured")

// Fields are values an extractor may suggest from free-text notes.
type Fields struct {
	CallerCode    string `json:"caller_code"`
	RequestedCode string `json:"requested_code"`
	CaseCode      string `json:"case_code"`
	Location      string `json:"location"`
}

type Extractor interface {
	Extract(ctx context.Context, notes string) (Fields, error)
}

type Transcriber interface {
	Transcribe(ctx context.Context, audio io.Reader, mime string) (string, error)
}

type Provider interface {
	Extractor
	Transcriber
	Enabled() bool
}

// New returns the configured provider. Only the no-op exists for now.
func New(name, apiKey string) Provider { return Noop{} }

type Noop struct{}

func (Noop) Enabled() bool { return false }
func (Noop) Extract(context.Context, string) (Fields, error) {
	return Fields{}, ErrDisabled
}
func (Noop) Transcribe(context.Context, io.Reader, string) (string, error) {
	return "", ErrDisabled
}
