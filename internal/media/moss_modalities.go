package media

// ScenarioConfig configures turn-taking responsiveness and environment description.
type scenarioConfig struct {
	Preset      ScenarioPreset `json:"preset,omitempty"`
	Description string         `json:"description,omitempty"`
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
type sessionUsage struct {
	AudioDurationMs uint64 `json:"audio_duration_ms"`
	VideoDurationMs uint64 `json:"video_duration_ms"`
	WebSearchCount  uint64 `json:"web_search_count"`
}

// MessageContentPart is one content block in a conversation.item.create message (`input_text` or `input_image`).
type messageContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// InputTextPart constructs an `input_text` content block.
func inputTextPart(text string) messageContentPart {
	return messageContentPart{Type: "input_text", Text: text}
}

// InputImagePart constructs an `input_image` content block from a `data:image/<fmt>;base64,...` URL.
func inputImagePart(dataURL string) messageContentPart {
	return messageContentPart{Type: "input_image", ImageURL: dataURL}
}
