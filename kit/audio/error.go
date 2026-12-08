package audio

import "fmt"

// ErrorKind classifies typed WAV encoding and decoding errors.
type ErrorKind int

const (
	ErrIO ErrorKind = iota
	ErrWavHeaderWrite
	ErrWavLimit
	ErrWavInvalid
	ErrWriteFile
	ErrWriteFileHeader
	ErrFlushFile
)

// AudioError is the typed error returned by WAV encoding, decoding, and file-writing operations.
type AudioError struct {
	Kind    ErrorKind
	Message string
	Path    string
	Err     error
}

// Error implements the error interface.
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
	case ErrWavLimit, ErrWavInvalid:
		return e.Message
	case ErrWriteFile:
		return fmt.Sprintf("sound: cannot write %s: %v", e.Path, e.Err)
	case ErrWriteFileHeader:
		return fmt.Sprintf("sound: %s: %v", e.Path, e.Err)
	case ErrFlushFile:
		return fmt.Sprintf("sound: cannot flush %s: %v", e.Path, e.Err)
	default:
		return e.Message
	}
}

// Unwrap returns the underlying error, if any.
func (e *AudioError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func newWavHeaderWriteError(err error) *AudioError { return &AudioError{Kind: ErrWavHeaderWrite, Err: err} }
func newWavLimitError(msg string) *AudioError      { return &AudioError{Kind: ErrWavLimit, Message: msg} }
func newWavInvalidError(msg string) *AudioError    { return &AudioError{Kind: ErrWavInvalid, Message: msg} }
func newWriteFileError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrWriteFile, Path: path, Err: err}
}
func newWriteFileHeaderError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrWriteFileHeader, Path: path, Err: err}
}
func newFlushFileError(path string, err error) *AudioError {
	return &AudioError{Kind: ErrFlushFile, Path: path, Err: err}
}
