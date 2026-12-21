package media

// AudioProfile is the negotiated audio/video bitrate preset on media.configure / media.configured.
type AudioProfile string

const (
	AudioProfileStandard AudioProfile = "standard"
	AudioProfileLow      AudioProfile = "low"
	AudioProfileCustom   AudioProfile = "custom"
)

// ScenarioPreset controls turn-taking sensitivity in MOSS-Live-1.1 session.scenario.
type ScenarioPreset string

const (
	ScenarioEager    ScenarioPreset = "eager"
	ScenarioNormal   ScenarioPreset = "normal"
	ScenarioCautious ScenarioPreset = "cautious"
)

// ScenarioConfig configures turn-taking responsiveness and environment description.
type ScenarioConfig struct {
	Preset      ScenarioPreset `json:"preset,omitempty"`
	Description string         `json:"description,omitempty"`
}

// WakePolicyType selects how a paused MOSS-Live-1.1 session wakes from standby.
type WakePolicyType string

const (
	WakePolicySpeech          WakePolicyType = "speech"
	WakePolicySpeechAndVision WakePolicyType = "speech_and_vision"
	WakePolicyNone            WakePolicyType = "none"
)

// WakePolicy configures server-side standby wake behavior when idle_timeout_s is enabled.
type WakePolicy struct {
	Type         WakePolicyType `json:"type"`
	VADThreshold *float64       `json:"vad_threshold,omitempty"`
}

// VideoCodec is a supported realtime video codec negotiated via media.configure / media.configured.
type VideoCodec string

const (
	VideoCodecVP8  VideoCodec = "vp8"
	VideoCodecVP9  VideoCodec = "vp9"
	VideoCodecH264 VideoCodec = "h264"
)

// VideoStreamSpec specifies MOSS-Live-1.1 video.stream parameters requested in media.configure
// (`codecs`) and echoed in media.configured (`codec`).
type VideoStreamSpec struct {
	Codecs             []VideoCodec `json:"codecs,omitempty"`
	Codec              VideoCodec   `json:"codec,omitempty"`
	FPS                *uint32      `json:"fps,omitempty"`
	BitrateKbps        *uint32      `json:"bitrate_kbps,omitempty"`
	KeyframeIntervalMs *uint32      `json:"keyframe_interval_ms,omitempty"`
	MaxLongSide        *uint32      `json:"max_long_side,omitempty"`
}

// VideoConfig specifies MOSS-Live-1.1 `video` negotiation and server frame-sampling options.
type VideoConfig struct {
	Stream      *VideoStreamSpec `json:"stream,omitempty"`
	MaxLongSide *uint32          `json:"max_long_side,omitempty"`
	JPEGQuality *float64         `json:"jpeg_quality,omitempty"`
	IntervalMs  *uint32          `json:"interval_ms,omitempty"`
}

// Clone returns a deep copy of VideoConfig.
func (c VideoConfig) Clone() VideoConfig {
	cp := VideoConfig{}
	if c.Stream != nil {
		st := *c.Stream
		if len(st.Codecs) > 0 {
			st.Codecs = append([]VideoCodec(nil), st.Codecs...)
		}
		if st.FPS != nil {
			v := *st.FPS
			st.FPS = &v
		}
		if st.BitrateKbps != nil {
			v := *st.BitrateKbps
			st.BitrateKbps = &v
		}
		if st.KeyframeIntervalMs != nil {
			v := *st.KeyframeIntervalMs
			st.KeyframeIntervalMs = &v
		}
		if st.MaxLongSide != nil {
			v := *st.MaxLongSide
			st.MaxLongSide = &v
		}
		cp.Stream = &st
	}
	if c.MaxLongSide != nil {
		v := *c.MaxLongSide
		cp.MaxLongSide = &v
	}
	if c.JPEGQuality != nil {
		v := *c.JPEGQuality
		cp.JPEGQuality = &v
	}
	if c.IntervalMs != nil {
		v := *c.IntervalMs
		cp.IntervalMs = &v
	}
	return cp
}

// Check validates VideoConfig against MOSS-Live-1.1 documented ranges.
func (c VideoConfig) Check() error {
	if c.Stream != nil {
		if len(c.Stream.Codecs) == 0 && c.Stream.Codec == "" {
			return newLimit("video.stream.codecs", "empty", "at least one codec")
		}
		if c.Stream.FPS != nil {
			if err := limitRangeUint32("video fps", *c.Stream.FPS, 1, 30); err != nil {
				return err
			}
		}
		if c.Stream.BitrateKbps != nil {
			if err := limitRangeUint32("video bitrate_kbps", *c.Stream.BitrateKbps, 16, 4000); err != nil {
				return err
			}
		}
		if c.Stream.KeyframeIntervalMs != nil {
			if err := limitRangeUint32("video keyframe_interval_ms", *c.Stream.KeyframeIntervalMs, 1000, 60000); err != nil {
				return err
			}
		}
		if c.Stream.MaxLongSide != nil {
			if err := limitRangeUint32("video stream max_long_side", *c.Stream.MaxLongSide, 128, 1920); err != nil {
				return err
			}
		}
	}
	if c.MaxLongSide != nil {
		if err := limitRangeUint32("video max_long_side", *c.MaxLongSide, 128, 1920); err != nil {
			return err
		}
	}
	if c.IntervalMs != nil {
		if err := limitRangeUint32("video interval_ms", *c.IntervalMs, 200, 5000); err != nil {
			return err
		}
	}
	return nil
}

// SessionUsage reports final billing metrics delivered in session.closed.data.usage.
type SessionUsage struct {
	AudioDurationMs uint64 `json:"audio_duration_ms"`
	VideoDurationMs uint64 `json:"video_duration_ms"`
	WebSearchCount  uint64 `json:"web_search_count"`
}

// MessageContentPart is one content block in a conversation.item.create message (`input_text` or `input_image`).
type MessageContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// InputTextPart constructs an `input_text` content block.
func InputTextPart(text string) MessageContentPart {
	return MessageContentPart{Type: "input_text", Text: text}
}

// InputImagePart constructs an `input_image` content block from a `data:image/<fmt>;base64,...` URL.
func InputImagePart(dataURL string) MessageContentPart {
	return MessageContentPart{Type: "input_image", ImageURL: dataURL}
}
