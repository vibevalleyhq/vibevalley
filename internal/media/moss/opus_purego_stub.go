//go:build !darwin && !linux

package moss

// NativeMLD1Hook is a cross-platform stub on platforms without purego.Dlopen support
// (e.g. Windows), ensuring CGO_ENABLED=0 builds succeed everywhere.
type NativeMLD1Hook struct{}

// LoadNativeMLD1 returns ErrNativeMLD1Unsupported on non-unix platforms.
func LoadNativeMLD1(_ string) (*NativeMLD1Hook, error) {
	return nil, ErrNativeMLD1Unsupported
}

// EncodeFrame returns ErrNativeMLD1Unsupported on non-unix platforms.
func (*NativeMLD1Hook) EncodeFrame(_ []byte, _ int) ([]byte, error) {
	return nil, ErrNativeMLD1Unsupported
}

// DecodeFrame returns ErrNativeMLD1Unsupported on non-unix platforms.
func (*NativeMLD1Hook) DecodeFrame(_ []byte, _ int) ([]byte, error) {
	return nil, ErrNativeMLD1Unsupported
}

// Close is a no-op on non-unix platforms.
func (*NativeMLD1Hook) Close() error {
	return nil
}
