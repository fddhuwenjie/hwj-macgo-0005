package framing

import (
	"testing"
)

func FuzzParseFrame(f *testing.F) {
	seed := []byte("MSEN\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	f.Add(seed)
	f.Add([]byte("random"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = ParseFrame(data)
	})
}
