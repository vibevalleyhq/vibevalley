package audio

import "vibevalley.dev/vibevalley/kit/audio/dsp"

// AudioError is the typed error returned by WAV and project-sound operations.
type AudioError = dsp.AudioError

// ErrorKind classifies an AudioError.
type ErrorKind = dsp.ErrorKind

// Re-exported ErrorKind constants matching v/audio/src/error.rs.
const (
	ErrIO                 = dsp.ErrIO
	ErrWavHeaderWrite     = dsp.ErrWavHeaderWrite
	ErrWavLimit           = dsp.ErrWavLimit
	ErrWavInvalid         = dsp.ErrWavInvalid
	ErrWriteFile          = dsp.ErrWriteFile
	ErrWriteFileHeader    = dsp.ErrWriteFileHeader
	ErrFlushFile          = dsp.ErrFlushFile
	ErrCreateDir          = dsp.ErrCreateDir
	ErrMissingDrawnEvents = dsp.ErrMissingDrawnEvents
	ErrMissingDrawnClip   = dsp.ErrMissingDrawnClip
	ErrMissingSourceFile  = dsp.ErrMissingSourceFile
	ErrEmptyProjectSound  = dsp.ErrEmptyProjectSound
	ErrStemWriterPanicked = dsp.ErrStemWriterPanicked
	ErrInvalidUTF8        = dsp.ErrInvalidUTF8
	ErrInvalidHex         = dsp.ErrInvalidHex
	ErrInvalidNumber      = dsp.ErrInvalidNumber
	ErrJSONSyntax         = dsp.ErrJSONSyntax
	ErrInvalidSpec        = dsp.ErrInvalidSpec
)
