//go:build !darwin || ios

package motion

func (g *motionGPUHost) UploadBuffer(data []float32) (int, error)             { return 0, nil }
func (g *motionGPUHost) UploadUint32Buffer(data []uint32) (int, error)        { return 0, nil }
func (g *motionGPUHost) WriteBuffer(id int, data []float32) (int, error)      { return 0, nil }
func (g *motionGPUHost) WriteUint32Buffer(id int, data []uint32) (int, error) { return 0, nil }
func (g *motionGPUHost) CompileMesh(source, uniformsJSON, inputsJSON string) (int, error) {
	return 0, nil
}
func (g *motionGPUHost) DrawMesh(meshID, targetID, vBufID, vertexCount, idxBufID, indexCount, iBufID, instanceCount int, uniformsJSON, inputIDsJSON, blend string, depthWrite bool) error {
	return nil
}
