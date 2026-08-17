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

func TestDecoderResyncBudgetRestartsAfterValidFrame(t *testing.T) {
	noise := []byte{0x00, 0x01, 0x02}
	first := frameBytes(t, 10)
	second := frameBytes(t, 11)
	input := make([]byte, 0, len(noise)*2+len(first)+len(second))
	input = append(input, noise...)
	input = append(input, first...)
	input = append(input, noise...)
	input = append(input, second...)

	d := NewDecoder(WithMaxResync(4))
	frames, err := d.Push(input)
	if err != nil {
		drained, drainErr := d.Push(nil)
		if drainErr != nil {
			t.Fatalf("push returned %v and buffered frame could not be read: %v", err, drainErr)
		}
		t.Fatalf("independent resync stages shared one budget: err=%v frames=%v drained=%v", err, frameSequences(frames), frameSequences(drained))
	}
	if got := frameSequences(frames); len(got) != 2 || got[0] != 10 || got[1] != 11 {
		t.Fatalf("frames = %v, want [10 11]", got)
	}

	for _, seq := range []uint16{20, 21} {
		oneStage := NewDecoder(WithMaxResync(4))
		chunk := append(append([]byte{}, noise...), frameBytes(t, seq)...)
		got, pushErr := oneStage.Push(chunk)
		if pushErr != nil || len(got) != 1 || got[0].Sequence != seq {
			t.Fatalf("single resync stage for sequence %d failed: frames=%v err=%v", seq, frameSequences(got), pushErr)
		}
	}
}

func frameSequences(frames []*framing.Frame) []uint16 {
	sequences := make([]uint16, len(frames))
	for i, frame := range frames {
		sequences[i] = frame.Sequence
	}
	return sequences
}
