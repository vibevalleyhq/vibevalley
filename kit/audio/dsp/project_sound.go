package dsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StereoSource references borrowed planar left and right float32 channels.
type StereoSource struct {
	Left  []float32
	Right []float32
}

// FileSource maps a relative file key to a StereoSource.
type FileSource struct {
	Key    string
	Source StereoSource
}

// DrawnClipSource maps a draw index to a StereoSource.
type DrawnClipSource struct {
	DrawIndex int64
	Source    StereoSource
}

// ProjectSoundRenderOutput holds paths and optional waveform peaks produced by RenderProjectSound.
type ProjectSoundRenderOutput struct {
	MasterPath string
	StemPaths  map[string]string
	Waves      map[string][]float32
}

// SiblingWavPath computes base with its single extension replaced by .<name>.wav.
func SiblingWavPath(base, name string) string {
	dir := filepath.Dir(base)
	fileName := filepath.Base(base)
	if fileName == "." || fileName == "" || fileName == string(filepath.Separator) {
		fileName = "sound"
	}
	stem := fileName
	if idx := strings.LastIndexByte(fileName, '.'); idx > 0 {
		stem = fileName[:idx]
	}
	nextName := fmt.Sprintf("%s.%s.wav", stem, name)
	if dir == "." && !strings.HasPrefix(base, ".") && !strings.ContainsRune(base, filepath.Separator) {
		return nextName
	}
	return filepath.Join(dir, nextName)
}

func resolveClipSource(
	clip *SoundClipSpec,
	fileSources []FileSource,
	drawnClips []DrawnClipSource,
	drawnEvents *StereoSource,
) (StereoSource, error) {
	if clip.Draw != nil {
		k := *clip.Draw
		if k < 0 {
			if drawnEvents == nil {
				return StereoSource{}, NewMissingDrawnEventsError()
			}
			return *drawnEvents, nil
		}
		for _, dc := range drawnClips {
			if dc.DrawIndex == k {
				return dc.Source, nil
			}
		}
		return StereoSource{}, NewMissingDrawnClipError(k)
	}
	src := ""
	if clip.Src != nil {
		src = *clip.Src
	}
	for _, fs := range fileSources {
		if fs.Key == src {
			return fs.Source, nil
		}
	}
	return StereoSource{}, NewMissingSourceFileError(src)
}

type resolvedClip struct {
	spec    *SoundClipSpec
	src     StereoSource
	duckEnv []float32
}

func buildStem(clips []resolvedClip, frames int) (left, right []float32) {
	if len(clips) == 1 {
		rc := clips[0]
		c := rc.spec
		srcLen := min(len(rc.src.Left), len(rc.src.Right))
		if !c.LoopClip &&
			rc.duckEnv == nil &&
			c.At == 0.0 &&
			c.From == 0.0 &&
			c.Gain == 0.0 &&
			c.FadeIn == 0.0 &&
			c.FadeOut == 0.0 &&
			c.Length == nil &&
			srcLen == frames &&
			frames > 0 {
			l := make([]float32, frames)
			r := make([]float32, frames)
			copy(l, rc.src.Left[:frames])
			copy(r, rc.src.Right[:frames])
			return l, r
		}
	}
	if frames <= 0 {
		return nil, nil
	}
	inputs := make([]ClipMixInput, len(clips))
	for i, rc := range clips {
		inputs[i] = ClipMixInput{
			At:       rc.spec.At,
			Gain:     rc.spec.Gain,
			FadeIn:   rc.spec.FadeIn,
			FadeOut:  rc.spec.FadeOut,
			From:     rc.spec.From,
			Length:   rc.spec.Length,
			LoopClip: rc.spec.LoopClip,
			SrcLeft:  rc.src.Left,
			SrcRight: rc.src.Right,
			DuckEnv:  rc.duckEnv,
		}
	}
	return MixStem(inputs, frames)
}

func scaleStereo(left, right []float32, gain float32) {
	if gain == 1.0 {
		return
	}
	for i := range left {
		left[i] *= gain
	}
	for i := range right {
		right[i] *= gain
	}
}

// RenderProjectSound mixes stems, applies voice ducking, EBU R128 loudness normalization,
// 4x true-peak limiting, optional waveform peaks, and writes stem & master WAV files.
func RenderProjectSound(
	spec *ProjectSoundSpec,
	duration float64,
	basePath string,
	includeWaves bool,
	writeStems bool,
	fileSources []FileSource,
	drawnClips []DrawnClipSource,
	drawnEvents *StereoSource,
) (*ProjectSoundRenderOutput, error) {
	if dir := filepath.Dir(basePath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, NewCreateDirError(dir, err)
		}
	}
	frames := max(int(math.Round(duration*SampleRate)), 0)

	type stereoBuf struct {
		left  []float32
		right []float32
	}
	stems := make(map[string]stereoBuf)

	if len(spec.Voice) > 0 {
		voiceClips := make([]resolvedClip, 0, len(spec.Voice))
		for i := range spec.Voice {
			src, err := resolveClipSource(&spec.Voice[i], fileSources, drawnClips, drawnEvents)
			if err != nil {
				return nil, err
			}
			voiceClips = append(voiceClips, resolvedClip{spec: &spec.Voice[i], src: src})
		}
		l, r := buildStem(voiceClips, frames)
		stems["voice"] = stereoBuf{left: l, right: r}
	}

	needsSpeech := false
	for i := range spec.Music {
		if spec.Music[i].Duck != nil {
			needsSpeech = true
			break
		}
	}
	var speech []SpeechInterval
	if needsSpeech {
		if v, ok := stems["voice"]; ok {
			speech = DetectSpeech(v.left, v.right)
		}
	}

	if len(spec.Music) > 0 {
		duckCache := make(map[uint64][]float32)
		for i := range spec.Music {
			if spec.Music[i].Duck != nil {
				by := *spec.Music[i].Duck
				bits := math.Float64bits(by)
				if _, ok := duckCache[bits]; !ok {
					duckCache[bits] = DuckEnvelope(speech, by, frames)
				}
			}
		}
		musicClips := make([]resolvedClip, 0, len(spec.Music))
		for i := range spec.Music {
			src, err := resolveClipSource(&spec.Music[i], fileSources, drawnClips, drawnEvents)
			if err != nil {
				return nil, err
			}
			var env []float32
			if spec.Music[i].Duck != nil {
				env = duckCache[math.Float64bits(*spec.Music[i].Duck)]
			}
			musicClips = append(musicClips, resolvedClip{spec: &spec.Music[i], src: src, duckEnv: env})
		}
		l, r := buildStem(musicClips, frames)
		stems["music"] = stereoBuf{left: l, right: r}
	}

	negOne := int64(-1)
	eventsSynthetic := SoundClipSpec{
		Draw: &negOne,
	}
	effectClips := make([]resolvedClip, 0, len(spec.Effects)+1)
	for i := range spec.Effects {
		src, err := resolveClipSource(&spec.Effects[i], fileSources, drawnClips, drawnEvents)
		if err != nil {
			return nil, err
		}
		effectClips = append(effectClips, resolvedClip{spec: &spec.Effects[i], src: src})
	}
	if drawnEvents != nil {
		effectClips = append(effectClips, resolvedClip{spec: &eventsSynthetic, src: *drawnEvents})
	}
	if len(effectClips) > 0 {
		l, r := buildStem(effectClips, frames)
		stems["effects"] = stereoBuf{left: l, right: r}
	}

	if len(stems) == 0 {
		return nil, NewEmptyProjectSoundError()
	}

	stemPaths := make(map[string]string)
	if writeStems {
		layers := make([]string, 0, len(stems))
		for layer := range stems {
			layers = append(layers, layer)
		}
		slices.Sort(layers)
		for _, layer := range layers {
			p := SiblingWavPath(basePath, layer)
			stemPaths[layer] = p
			buf := stems[layer]
			if err := WriteWavF32(p, buf.left, buf.right, uint32(SampleRate)); err != nil {
				return nil, err
			}
		}
	}
	masterPath := SiblingWavPath(basePath, "sound")

	var sumL, sumR []float32
	for _, layer := range LayerNames {
		buf, ok := stems[layer]
		if !ok {
			continue
		}
		if sumL == nil {
			sumL = slices.Clone(buf.left)
			sumR = slices.Clone(buf.right)
		} else {
			AddIntoF32(sumL, buf.left)
			AddIntoF32(sumR, buf.right)
		}
	}
	if sumL == nil {
		sumL = make([]float32, frames)
		sumR = make([]float32, frames)
	}

	if spec.Master.Loudness != nil {
		if measured, ok := LoudnessIntegrated(sumL, sumR, 0, -1); ok {
			gain := float32(math.Pow(10.0, (*spec.Master.Loudness-measured)/20.0))
			scaleStereo(sumL, sumR, gain)
		}
	}

	ceiling := float32(math.Pow(10.0, math.Min(spec.Master.Peak, 0.0)/20.0))
	mixedL, mixedR, limited := LimiterLimited(sumL, sumR, ceiling, 0.005, 0.05)
	if !limited {
		mixedL, mixedR = sumL, sumR
	}

	if err := WriteWavI16(masterPath, mixedL, mixedR, uint32(SampleRate)); err != nil {
		return nil, err
	}

	waves := make(map[string][]float32)
	if includeWaves {
		for layer, buf := range stems {
			waves[layer] = WaveformPeaks(buf.left, buf.right, duration, 2000)
		}
		waves["master"] = WaveformPeaks(mixedL, mixedR, duration, 2000)
	}

	return &ProjectSoundRenderOutput{
		MasterPath: masterPath,
		StemPaths:  stemPaths,
		Waves:      waves,
	}, nil
}

// Strict typed JSON decoding for ProjectSoundSpec (zero map[string]any).

type rawProjectSound struct {
	Voice   *json.RawMessage `json:"voice"`
	Music   *json.RawMessage `json:"music"`
	Effects *json.RawMessage `json:"effects"`
	Events  *json.RawMessage `json:"events"`
	Master  *json.RawMessage `json:"master"`
}

type rawSoundMaster struct {
	Loudness *json.RawMessage `json:"loudness"`
	Peak     *json.RawMessage `json:"peak"`
}

type rawSoundClip struct {
	Src     *json.RawMessage `json:"src"`
	Draw    *json.RawMessage `json:"draw"`
	At      *json.RawMessage `json:"at"`
	Gain    *json.RawMessage `json:"gain"`
	FadeIn  *json.RawMessage `json:"fadeIn"`
	FadeOut *json.RawMessage `json:"fadeOut"`
	From    *json.RawMessage `json:"from"`
	Length  *json.RawMessage `json:"length"`
	Loop    *json.RawMessage `json:"loop"`
	Duck    *json.RawMessage `json:"duck"`
}

func isRawNull(raw *json.RawMessage) bool {
	return raw == nil || bytes.Equal(bytes.TrimSpace(*raw), []byte("null"))
}

func decodeOptString(raw *json.RawMessage, key string) (*string, error) {
	if isRawNull(raw) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(*raw, &s); err != nil {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: %s must be a string", key))
	}
	return &s, nil
}

func decodeOptInt64(raw *json.RawMessage, key string) (*int64, error) {
	if isRawNull(raw) {
		return nil, nil
	}
	var f float64
	if err := json.Unmarshal(*raw, &f); err != nil {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: %s must be an integer", key))
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < float64(math.MinInt64) || f > float64(math.MaxInt64) {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: %s must be an integer", key))
	}
	v := int64(f)
	return &v, nil
}

func decodeOptFloat64(raw *json.RawMessage, key string) (*float64, error) {
	if isRawNull(raw) {
		return nil, nil
	}
	var f float64
	if err := json.Unmarshal(*raw, &f); err != nil {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: %s must be a number", key))
	}
	return &f, nil
}

func decodeReqFloat64(raw *json.RawMessage, key string) (float64, error) {
	if isRawNull(raw) {
		return 0, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s", key))
	}
	var f float64
	if err := json.Unmarshal(*raw, &f); err != nil {
		return 0, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s", key))
	}
	return f, nil
}

func decodeReqBool(raw *json.RawMessage, key string) (bool, error) {
	if isRawNull(raw) {
		return false, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s", key))
	}
	var b bool
	if err := json.Unmarshal(*raw, &b); err != nil {
		return false, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s", key))
	}
	return b, nil
}

func decodeClip(raw json.RawMessage) (SoundClipSpec, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return SoundClipSpec{}, NewInvalidSpecError("sound spec: clip must be an object")
	}
	var rc rawSoundClip
	if err := json.Unmarshal(trimmed, &rc); err != nil {
		return SoundClipSpec{}, NewJSONSyntaxError(err.Error())
	}
	src, err := decodeOptString(rc.Src, "src")
	if err != nil {
		return SoundClipSpec{}, err
	}
	draw, err := decodeOptInt64(rc.Draw, "draw")
	if err != nil {
		return SoundClipSpec{}, err
	}
	at, err := decodeReqFloat64(rc.At, "at")
	if err != nil {
		return SoundClipSpec{}, err
	}
	gain, err := decodeReqFloat64(rc.Gain, "gain")
	if err != nil {
		return SoundClipSpec{}, err
	}
	fadeIn, err := decodeReqFloat64(rc.FadeIn, "fadeIn")
	if err != nil {
		return SoundClipSpec{}, err
	}
	fadeOut, err := decodeReqFloat64(rc.FadeOut, "fadeOut")
	if err != nil {
		return SoundClipSpec{}, err
	}
	from, err := decodeReqFloat64(rc.From, "from")
	if err != nil {
		return SoundClipSpec{}, err
	}
	length, err := decodeOptFloat64(rc.Length, "length")
	if err != nil {
		return SoundClipSpec{}, err
	}
	loopClip, err := decodeReqBool(rc.Loop, "loop")
	if err != nil {
		return SoundClipSpec{}, err
	}
	duck, err := decodeOptFloat64(rc.Duck, "duck")
	if err != nil {
		return SoundClipSpec{}, err
	}
	return SoundClipSpec{
		Src:      src,
		Draw:     draw,
		At:       at,
		Gain:     gain,
		FadeIn:   fadeIn,
		FadeOut:  fadeOut,
		From:     from,
		Length:   length,
		LoopClip: loopClip,
		Duck:     duck,
	}, nil
}

func decodeLayer(raw *json.RawMessage, key string) ([]SoundClipSpec, error) {
	if isRawNull(raw) {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s array", key))
	}
	trimmed := bytes.TrimSpace(*raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s array", key))
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, NewInvalidSpecError(fmt.Sprintf("sound spec: missing or invalid %s array", key))
	}
	out := make([]SoundClipSpec, len(items))
	for i, item := range items {
		c, err := decodeClip(item)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// ParseProjectSoundJSON validates and decodes a ProjectSoundSpec JSON document.
func ParseProjectSoundJSON(src string) (*ProjectSoundSpec, error) {
	trimmed := bytes.TrimSpace([]byte(src))
	if len(trimmed) == 0 {
		return nil, NewJSONSyntaxError("unexpected end of JSON")
	}
	if !json.Valid(trimmed) {
		return nil, NewJSONSyntaxError("invalid JSON syntax")
	}
	if trimmed[0] != '{' {
		return nil, NewInvalidSpecError("sound spec: expected JSON object")
	}
	var root rawProjectSound
	if err := json.Unmarshal(trimmed, &root); err != nil {
		return nil, NewJSONSyntaxError(err.Error())
	}
	voice, err := decodeLayer(root.Voice, "voice")
	if err != nil {
		return nil, err
	}
	music, err := decodeLayer(root.Music, "music")
	if err != nil {
		return nil, err
	}
	effects, err := decodeLayer(root.Effects, "effects")
	if err != nil {
		return nil, err
	}
	eventsPtr, err := decodeOptInt64(root.Events, "events")
	if err != nil || eventsPtr == nil {
		return nil, NewInvalidSpecError("sound spec: missing or invalid events")
	}
	if root.Master == nil || isRawNull(root.Master) {
		return nil, NewInvalidSpecError("sound spec: missing master")
	}
	masterTrimmed := bytes.TrimSpace(*root.Master)
	if len(masterTrimmed) == 0 || masterTrimmed[0] != '{' {
		return nil, NewInvalidSpecError("sound spec: master must be an object")
	}
	var rawMaster rawSoundMaster
	if err := json.Unmarshal(masterTrimmed, &rawMaster); err != nil {
		return nil, NewJSONSyntaxError(err.Error())
	}
	loudness, err := decodeOptFloat64(rawMaster.Loudness, "loudness")
	if err != nil {
		return nil, err
	}
	peak, err := decodeReqFloat64(rawMaster.Peak, "peak")
	if err != nil {
		return nil, err
	}
	return &ProjectSoundSpec{
		Voice:   voice,
		Music:   music,
		Effects: effects,
		Events:  *eventsPtr,
		Master: SoundMasterSpec{
			Loudness: loudness,
			Peak:     peak,
		},
	}, nil
}
