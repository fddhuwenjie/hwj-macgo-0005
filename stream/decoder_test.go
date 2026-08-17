package stream

import (
	"testing"

	"github.com/example/marine-telemetry/framing"
)

func frameBytes(t *testing.T, seq uint16) []byte {
	f := framing.NewFrame(seq, 0, 0, []framing.TLV{{Type: framing.TLVFragmentPayload, Value: []byte("data")}})
	b, err := f.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecoderSimpleChunk(t *testing.T) {
	d := NewDecoder()
	data := frameBytes(t, 1)
	frames, err := d.Push(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Sequence != 1 {
		t.Fatalf("bad frames: %+v", frames)
	}
}

func TestDecoderNoiseAndTruncation(t *testing.T) {
	d := NewDecoder()
	noise := []byte{0x00, 0x01, 0x02, 0x03}
	data := frameBytes(t, 5)
	// prepend noise, split into two parts
	part1 := append(noise, data[:len(data)/2]...)
	part2 := data[len(data)/2:]

	frames, err := d.Push(part1)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 0 {
		t.Fatalf("should not output incomplete frame")
	}
	frames, err = d.Push(part2)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Sequence != 5 {
		t.Fatalf("bad frames: %+v", frames)
	}
}

func TestDecoderBadCRCRecovery(t *testing.T) {
	d := NewDecoder()
	good := frameBytes(t, 1)
	bad := make([]byte, len(good))
	copy(bad, good)
	bad[len(bad)-1] ^= 0xff
	// stream: bad then good
	combined := append(bad, good...)
	frames, err := d.Push(combined)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Sequence != 1 {
		t.Fatalf("did not recover good frame: %+v", frames)
	}
}

func TestDecoderBoundedResyncDoesNotLoseFrames(t *testing.T) {
	d := NewDecoder(WithMaxResync(10))
	good := frameBytes(t, 2)
	// generate many bad bytes but no magic
	bad := make([]byte, 100)
	combined := append(bad, good...)
	frames, err := d.Push(combined)
	if err == nil {
		t.Fatal("expected resync limit error")
	}
	// even with error, good frame should be in buffer or lost? We must not lose it.
	// After error, buffer should retain good frame because resync limit reached before consuming it.
	// We can push additional data to complete.
	frames, err = d.Push(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].Sequence != 2 {
		t.Fatalf("good frame lost: %+v", frames)
	}
}
