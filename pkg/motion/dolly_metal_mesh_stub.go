//go:build !darwin || ios

package motion

func (g *dollyGPUHost) UploadBuffer(data []float32) (int, error)       { return 0, nil }
func (g *dollyGPUHost) UploadUint32Buffer(data []uint32) (int, error)  { return 0, nil }
func (g *dollyGPUHost) CompileMesh(source, uniformsJSON, inputsJSON string) (int, error) {
	return 0, nil
}
func (g *dollyGPUHost) DrawMesh(meshID, targetID, vBufID, vertexCount, idxBufID, indexCount, iBufID, instanceCount int, uniformsJSON, inputIDsJSON, blend string, depthWrite bool) error {
	return nil
}
