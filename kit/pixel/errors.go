// Package pixel implements VibeValley's pure-Go procedural 2:1 isometric Pixelcore
// Jiangnan courtyard engine, 16-bit procedural foley, procedural opening splash art,
// and cross-platform mygo/ui Canvas & shader rendering.
package pixel

import "fmt"

// ErrorKind classifies typed errors returned by kit/pixel operations.
type ErrorKind int

const (
	ErrInvalidViewport ErrorKind = iota + 1
	ErrInvalidPlotIndex
)

// DioramaError is a typed error returned by Pixelcore operations.
type DioramaError struct {
	Kind   ErrorKind
	Width  uint32
	Height uint32
	Index  int
	Count  int
}

func (e *DioramaError) Error() string {
	switch e.Kind {
	case ErrInvalidViewport:
		return fmt.Sprintf("invalid diorama viewport dimensions: %dx%d", e.Width, e.Height)
	case ErrInvalidPlotIndex:
		return fmt.Sprintf("plot index %d out of bounds (count %d)", e.Index, e.Count)
	default:
		return "diorama error"
	}
}
