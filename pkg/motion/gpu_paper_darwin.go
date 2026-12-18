//go:build darwin && !ios

package motion

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/ebitengine/purego/objc"
)

const defaultMotionShaderRoot = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/motion/Sources/MotionGraphics/Shader"

func motionShaderDir() string {
	if root := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_ROOT")); root != "" {
		return filepath.Join(root, "Sources", "MotionGraphics", "Shader")
	}
	return defaultMotionShaderRoot
}

func (g *motionGPUHost) ensurePaperNoiseTarget() (int, error) {
	g.mu.Lock()
	if g.noiseTargetID > 0 {
		id := g.noiseTargetID
		g.mu.Unlock()
		return id, nil
	}
	g.mu.Unlock()

	f, err := os.Open(filepath.Join(motionShaderDir(), "PaperNoise.png"))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	srcImg, _, err := image.Decode(f)
	if err != nil {
		return 0, err
	}
	b := srcImg.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), srcImg, b.Min, draw.Src)

	id, err := g.CreateTarget(b.Dx(), b.Dy(), "unorm")
	if err != nil {
		return 0, err
	}
	if err := g.UploadRGBA(id, rgba, false, false); err != nil {
		return 0, err
	}
	g.mu.Lock()
	g.noiseTargetID = id
	g.mu.Unlock()
	return id, nil
}

// CompileBuiltinShader compiles Motion's shipped Paper.metal or Grain.metal (with Sizing.metal)
// on Metal and returns (passID, noiseTargetID).
func (g *motionGPUHost) CompileBuiltinShader(kind, uniformsJSON string) (int, int, error) {
	if g == nil {
		return 0, 0, errors.New("motion gpu: nil host")
	}
	shaderFile := "Paper.metal"
	if kind == "grain" {
		shaderFile = "Grain.metal"
	}
	dir := motionShaderDir()
	sizingBytes, err := os.ReadFile(filepath.Join(dir, "Sizing.metal"))
	if err != nil {
		return 0, 0, err
	}
	shaderBytes, err := os.ReadFile(filepath.Join(dir, shaderFile))
	if err != nil {
		return 0, 0, err
	}
	noiseID, err := g.ensurePaperNoiseTarget()
	if err != nil {
		return 0, 0, err
	}

	var rawFields []gpuUniformField
	if uniformsJSON != "" {
		_ = json.Unmarshal([]byte(uniformsJSON), &rawFields)
	}
	fields, uSize, uStruct := layoutUniformFields(rawFields)

	fullMSL := `#include <metal_stdlib>
using namespace metal;
struct MotionQuad { float4 pos [[position]]; float2 uv; };
struct MotionInfo { float2 pixels; float2 size; };
vertex MotionQuad _vvBuiltinVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  MotionQuad o;
  o.pos = float4(p.x * 2.0f - 1.0f, 1.0f - p.y * 2.0f, 0.0f, 1.0f);
  o.uv = p;
  return o;
}
` + uStruct + "\n" + string(sizingBytes) + "\n" + string(shaderBytes)

	g.mu.Lock()
	defer g.mu.Unlock()
	var opts objc.ID
	if clsOpts := objc.GetClass("MTLCompileOptions"); clsOpts != 0 {
		opts = objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(clsOpts), g.selAlloc), g.selInit)
		if opts != 0 {
			objc.Send[struct{}](opts, objc.RegisterName("setFastMathEnabled:"), false)
			defer objc.Send[struct{}](opts, g.selRelease)
		}
	}
	var nsErr objc.ID
	lib := objc.Send[objc.ID](g.device, g.selNewLibWithSrc, g.nsString(fullMSL), opts, &nsErr)
	if lib == 0 {
		return 0, 0, fmt.Errorf("builtin %s shader does not compile: %s", kind, g.nsErrString(nsErr))
	}
	vfn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("_vvBuiltinVertex"))
	ffn := objc.Send[objc.ID](lib, g.selNewFnWithName, g.nsString("motionFragment"))
	if vfn == 0 || ffn == 0 {
		objc.Send[struct{}](lib, g.selRelease)
		return 0, 0, fmt.Errorf("builtin %s shader missing vertex/fragment entry", kind)
	}
	id := g.nextID
	g.nextID++
	g.passes[id] = &motionGPUPass{
		id:        id,
		lib:       lib,
		vfn:       vfn,
		ffn:       ffn,
		uniforms:  fields,
		uniformSz: uSize,
		pipelines: make(map[uint64]objc.ID),
	}
	return id, noiseID, nil
}
