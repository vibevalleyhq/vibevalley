package moss

// AudioProfile is the negotiated audio bitrate profile on media.configure / media.configured.
type AudioProfile string

const (
	AudioProfileDefault AudioProfile = "default"
	AudioProfileLow     AudioProfile = "low"
)

// VideoCodec is a supported realtime video codec negotiated via media.configure / media.configured.
type VideoCodec string

const (
	VideoCodecVP8  VideoCodec = "vp8"
	VideoCodecVP9  VideoCodec = "vp9"
	VideoCodecH264 VideoCodec = "h264"
)

// VideoStreamConfig specifies video stream parameters requested in media.configure
// and echoed in media.configured.
type VideoStreamConfig struct {
	Codec   VideoCodec `json:"codec"`
	Width   *uint32    `json:"width,omitempty"`
	Height  *uint32    `json:"height,omitempty"`
	FPS     *uint32    `json:"fps,omitempty"`
	Bitrate *uint32    `json:"bitrate,omitempty"`
}

// Check validates VideoStreamConfig against MOSS documented ranges.
func (c VideoStreamConfig) Check() error {
	if c.FPS != nil {
		if err := limitRangeUint32("video fps", *c.FPS, 1, 60); err != nil {
			return err
		}
	}
	if c.Width != nil {
		if err := limitRangeUint32("video width", *c.Width, 64, 3840); err != nil {
			return err
		}
	}
	if c.Height != nil {
		if err := limitRangeUint32("video height", *c.Height, 64, 2160); err != nil {
			return err
		}
	}
	return nil
}
