package dsp

// SampleRate is the frames per second of every stem and of the mix (48 kHz).
const SampleRate = 48000.0

// LayerNames lists the clip layers in the order they mix, each named as its stem is.
var LayerNames = []string{"voice", "music", "effects"}

// SoundClipSpec describes a single clip placed onto a stem layer.
type SoundClipSpec struct {
	// Src is a file path relative to the project folder (optional when Draw is set).
	Src *string `json:"src"`
	// Draw is the index of a rendered clip buffer (optional when Src is set).
	Draw *int64 `json:"draw"`
	// At is where the clip starts in the project, in seconds.
	At float64 `json:"at"`
	// Gain is the clip level in the mix, in dB.
	Gain float64 `json:"gain"`
	// FadeIn is the fade-in duration from the clip start, in seconds.
	FadeIn float64 `json:"fadeIn"`
	// FadeOut is the fade-out duration before the clip end, in seconds.
	FadeOut float64 `json:"fadeOut"`
	// From is the start offset within the source audio, in seconds.
	From float64 `json:"from"`
	// Length is how much of the clip to play, in seconds; nil plays to the end.
	Length *float64 `json:"length"`
	// LoopClip controls whether the clip repeats from From until Length or the end.
	LoopClip bool `json:"loop"`
	// Duck (music only) is the dB attenuation applied under detected voice speech.
	Duck *float64 `json:"duck"`
}

// SoundMasterSpec specifies mastering loudness target and peak limiter ceiling.
type SoundMasterSpec struct {
	// Loudness is the target integrated loudness in LUFS (e.g. -14 web, -16 podcast); nil keeps mix level.
	Loudness *float64 `json:"loudness"`
	// Peak is the highest true peak ceiling in dBFS; a limiter keeps the mix under it.
	Peak float64 `json:"peak"`
}

// ProjectSoundSpec describes a full multi-stem audio mix specification.
type ProjectSoundSpec struct {
	Voice   []SoundClipSpec `json:"voice"`
	Music   []SoundClipSpec `json:"music"`
	Effects []SoundClipSpec `json:"effects"`
	Events  int64           `json:"events"`
	Master  SoundMasterSpec `json:"master"`
}
