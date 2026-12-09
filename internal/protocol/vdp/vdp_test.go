package vdp

import (
	"encoding/json"
	"testing"
)

func FuzzVdpErrorUnmarshal(f *testing.F) {
	f.Add([]byte(`{"code":-32602,"message":"invalid params"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var vdpErr VdpError
		_ = json.Unmarshal(data, &vdpErr)
	})
}
