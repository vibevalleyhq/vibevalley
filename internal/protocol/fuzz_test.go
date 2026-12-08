package protocol

import (
	"encoding/json"
	"testing"
)

func FuzzProtocolUnmarshal(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"status":"available","path":"/usr/bin/claude","version":"1.0"}`),
		[]byte(`{"status":"not_found"}`),
		[]byte(`{"status":"checking"}`),
		[]byte(`{"status":"unsupported","reason":"os"}`),
		[]byte(`{"seq":1,"board":{"seq":1,"issues":[]},"sessions":{"seq":1,"sessions":[],"machines":[]}}`),
		[]byte(`{"code":-32602,"message":"invalid params"}`),
		[]byte(`{}`),
		[]byte(`null`),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var inst Installation
		_ = json.Unmarshal(data, &inst)

		var bundle SliceBundle
		_ = json.Unmarshal(data, &bundle)

		var vdpErr VdpError
		_ = json.Unmarshal(data, &vdpErr)
	})
}
