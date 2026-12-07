package dsp

import (
	"fmt"
)

// ErrorKind classifies typed audio encoding, decoding, and project-sound errors.
type ErrorKind int

const (
	// ErrIO indicates a generic I/O failure.
	ErrIO ErrorKind = iota
	// ErrWavHeaderWrite indicates failure writing the 44-byte RIFF/WAVE header.
	ErrWavHeaderWrite
	// ErrWavLimit indicates WAV header field overflow or 4 GiB RIFF limit exceeded.
	ErrWavLimit
	// ErrWavInvalid indicates malformed or unsupported WAV data during decoding or validation.
	ErrWavInvalid
	// ErrWriteFile indicates failure creating or writing a WAV file at Path.
	ErrWriteFile
	// ErrWriteFileHeader indicates failure writing a WAV header to Path.
	ErrWriteFileHeader
	// ErrFlushFile indicates failure flushing a WAV file at Path.
	ErrFlushFile
	// ErrCreateDir indicates failure creating an output directory for sound rendering.
	ErrCreateDir
	// ErrMissingDrawnEvents indicates missing drawn events stereo source buffer.
	ErrMissingDrawnEvents
	// ErrMissingDrawnClip indicates missing drawn clip stereo source buffer for DrawIndex.
	ErrMissingDrawnClip
	// ErrMissingSourceFile indicates missing file stereo source buffer for SourceFile.
	ErrMissingSourceFile
	// ErrEmptyProjectSound indicates a ProjectSoundSpec declared no clips or events to render.
	ErrEmptyProjectSound
	// ErrStemWriterPanicked indicates a background stem writer panicked.
	ErrStemWriterPanicked
	// ErrInvalidUTF8 indicates invalid UTF-8 encountered while parsing JSON.
	ErrInvalidUTF8
	// ErrInvalidHex indicates invalid hexadecimal digits in a \uXXXX escape sequence.
	ErrInvalidHex
	// ErrInvalidNumber indicates an invalid JSON numeric literal.
	ErrInvalidNumber
	// ErrJSONSyntax indicates invalid JSON syntax while parsing a ProjectSoundSpec.
	ErrJSONSyntax
	// ErrInvalidSpec indicates an invalid or missing field in a ProjectSoundSpec.
	ErrInvalidSpec
)

// AudioError is the typed error for WAV encoding/decoding/writing and multi-stem
// project sound parsing and rendering (matching v/audio/src/error.rs).
type AudioError struct {
	Kind       ErrorKind
	Message    string
	Path       string
	DrawIndex  int64
	SourceFile string
	Context    string
	Text       string
	Err        error
}

// Error implements the error interface with messages matching v/audio/src/error.rs.
func (e *AudioError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ErrIO:
		if e.Err != nil {
			return e.Err.Error()
		}
		return e.Message
	case ErrWavHeaderWrite:
		return fmt.Sprintf("failed to write WAV header: %v", e.Err)
	case ErrWavLimit, ErrWavInvalid, ErrJSONSyntax, ErrInvalidSpec:
		return e.Message
	case ErrWriteFile:
		return fmt.Sprintf("sound: cannot write %s: %v", e.Path, e.Err)
	case ErrWriteFileHeader:
		return fmt.Sprintf("sound: %s: %v", e.Path, e.Err)
	case ErrFlushFile:
		return fmt.Sprintf("sound: cannot flush %s: %v", e.Path, e.Err)
	case ErrCreateDir:
		return fmt.Sprintf("sound: cannot create %s: %v", e.Path, e.Err)
	case ErrMissingDrawnEvents:
		return "sound: missing drawn events buffer"
	case ErrMissingDrawnClip:
		return fmt.Sprintf("sound: missing drawn clip buffer %d", e.DrawIndex)
	case ErrMissingSourceFile:
		return fmt.Sprintf("sound: no file %s", e.SourceFile)
	case ErrEmptyProjectSound:
		return "sound: the project declares a sound with nothing in it"
	case ErrStemWriterPanicked:
		return "sound: stem writer thread panicked"
	case ErrInvalidUTF8:
		return fmt.Sprintf("invalid UTF-8 in %s", e.Context)
	case ErrInvalidHex:
		return fmt.Sprintf("invalid hex in \\u%s", e.Text)
	case ErrInvalidNumber:
		return fmt.Sprintf("invalid JSON number '%s'", e.Text)
	default:
		return e.Message
	}
}

// Unwrap returns the underlying cause error, if any.
func (e *AudioError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// NewIOError wraps a generic I/O error.
func NewIOError(err error) *AudioError {
	return &AudioError{Kind: ErrIO, Err: err}
}

// NewWavHeaderWriteError wraps a WAV header write failure.
func NewWavHeaderWriteError(err error) *AudioError {
	return &AudioError{Kind: ErrWavHeaderWrite, Err: err}
}

// NewWavLimitError creates a WAV size or field overflow error.
func NewWavLimitError(msg string) *AudioError {
	return &AudioError{Kind: ErrWavLimit, Message: msg}
}

// NewWavInvalidError creates a WAV validation or decoding error.
func NewWavInvalidError(msg string) *AudioError {
	return &AudioError{Kind: ErrWavInvalid, Message: msg}
}

// NewWriteFileError wraps a file creation/write error.
func NewWriteFileError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrWriteFile, Path: path, Err: err}
}

// NewWriteFileHeaderError wraps a WAV header write error for a specific file.
func NewWriteFileHeaderError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrWriteFileHeader, Path: path, Err: err}
}

// NewFlushFileError wraps a file flush error.
func NewFlushFileError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrFlushFile, Path: path, Err: err}
}

// NewCreateDirError wraps a directory creation error.
func NewCreateDirError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrCreateDir, Path: path, Err: err}
}

// NewMissingDrawnEventsError returns a missing drawn events buffer error.
func NewMissingDrawnEventsError() *AudioError {
	return &AudioError{Kind: ErrMissingDrawnEvents}
}

// NewMissingDrawnClipError returns a missing drawn clip buffer error.
func NewMissingDrawnClipError(idx int64) *AudioError {
	return &AudioError{Kind: ErrMissingDrawnClip, DrawIndex: idx}
}

// NewMissingSourceFileError returns a missing source file error.
func NewMissingSourceFileError(src string) *AudioError {
	return &AudioError{Kind: ErrMissingSourceFile, SourceFile: src}
}

// NewEmptyProjectSoundError returns an empty project sound error.
func NewEmptyProjectSoundError() *AudioError {
	return &AudioError{Kind: ErrEmptyProjectSound}
}

// NewJSONSyntaxError creates a JSON syntax error.
func NewJSONSyntaxError(msg string) *AudioError {
	return &AudioError{Kind: ErrJSONSyntax, Message: msg}
}

// NewInvalidSpecError creates a ProjectSoundSpec validation error.
func NewInvalidSpecError(msg string) *AudioError {
	return &AudioError{Kind: ErrInvalidSpec, Message: msg}
}
