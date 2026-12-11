//go:build !darwin || ios

package motion

func (g *motionGPUHost) CompileBuiltinShader(kind, uniformsJSON string) (int, int, error) {
	return 0, 0, nil
}
