package marine_telemetry_test

import (
	"encoding/binary"
	"testing"

	"github.com/example/marine-telemetry/framing"
	"github.com/example/marine-telemetry/reassembly"
	"github.com/example/marine-telemetry/stream"
)

func reusableBufferFrame(t *testing.T, seq uint16, msgID uint32, payload string) []byte {
	t.Helper()
	tlvs := []framing.TLV{
		{Type: framing.TLVMessageID, Value: make([]byte, 4)},
		{Type: framing.TLVFragmentIndex, Value: make([]byte, 2)},
		{Type: framing.TLVFragmentCount, Value: make([]byte, 2)},
		{Type: framing.TLVFragmentPayload, Value: []byte(payload)},
		{Type: framing.TLVTotalLength, Value: make([]byte, 4)},
	}
	binary.BigEndian.PutUint32(tlvs[0].Value, msgID)
	binary.BigEndian.PutUint16(tlvs[1].Value, 0)
	binary.BigEndian.PutUint16(tlvs[2].Value, 1)
	binary.BigEndian.PutUint32(tlvs[4].Value, uint32(len(payload)))
	encoded, err := framing.NewFrame(seq, 0, framing.FlagFragment, tlvs).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestFullParseReassemble(t *testing.T) {
	// Encode a 2-fragment message
	msgID := uint32(123)
	count := uint16(2)
	payloads := [][]byte{[]byte("Hello"), []byte(" World")}
	totalLen := uint32(len(payloads[0]) + len(payloads[1]))

	var frames []*framing.Frame
	for i, p := range payloads {
		tlvs := []framing.TLV{
			{Type: framing.TLVMessageID, Value: make([]byte, 4)},
			{Type: framing.TLVFragmentIndex, Value: make([]byte, 2)},
			{Type: framing.TLVFragmentCount, Value: make([]byte, 2)},
			{Type: framing.TLVFragmentPayload, Value: p},
			{Type: framing.TLVTotalLength, Value: make([]byte, 4)},
		}
		binary.BigEndian.PutUint32(tlvs[0].Value, msgID)
		binary.BigEndian.PutUint16(tlvs[1].Value, uint16(i))
		binary.BigEndian.PutUint16(tlvs[2].Value, count)
		binary.BigEndian.PutUint32(tlvs[4].Value, totalLen)
		f := framing.NewFrame(uint16(i+1), 0, framing.FlagFragment, tlvs)
		frames = append(frames, f)
	}

	// Marshal frames
	var streamBytes []byte
	for _, f := range frames {
		b, err := f.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		streamBytes = append(streamBytes, b...)
	}

	// Feed through stream decoder and reassembler with noise and truncation
	dec := stream.NewDecoder(stream.WithMaxResync(32))
	asm := reassembly.NewAssembler(reassembly.DefaultConfig())

	// Split into chunks with noise
	chunks := [][]byte{
		{0x00, 0x01}, // noise
		streamBytes[:len(streamBytes)/2],
		streamBytes[len(streamBytes)/2:],
	}

	var delivered []byte
	for _, chunk := range chunks {
		fs, err := dec.Push(chunk)
		if err != nil {
			t.Fatalf("decoder error: %v", err)
		}
		for _, f := range fs {
			msg, err := asm.Push(f)
			if err != nil {
				t.Fatalf("assembler error: %v", err)
			}
			if msg != nil {
				delivered = msg
			}
		}
	}
	if string(delivered) != "Hello World" {
		t.Fatalf("delivered %q", delivered)
	}
}

func TestReusableReceiveBufferIsolation(t *testing.T) {
	t.Run("partial decoder input", func(t *testing.T) {
		encoded := reusableBufferFrame(t, 10, 100, "alpha")
		split := len(encoded) / 2
		receive := make([]byte, len(encoded))
		copy(receive, encoded[:split])

		decoder := stream.NewDecoder()
		frames, err := decoder.Push(receive[:split])
		if err != nil || len(frames) != 0 {
			t.Fatalf("first partial push: frames=%d err=%v", len(frames), err)
		}

		copy(receive, encoded[split:])
		frames, err = decoder.Push(receive[:len(encoded)-split])
		if err != nil || len(frames) != 1 {
			t.Fatalf("reused receive buffer did not complete frame: frames=%d err=%v", len(frames), err)
		}
		msgID, _ := frames[0].GetTLV(framing.TLVMessageID)
		payload, _ := frames[0].GetTLV(framing.TLVFragmentPayload)
		if binary.BigEndian.Uint32(msgID) != 100 || string(payload) != "alpha" {
			t.Fatalf("decoded frame changed: messageID=%d payload=%q", binary.BigEndian.Uint32(msgID), payload)
		}
	})

	t.Run("parsed frame snapshot", func(t *testing.T) {
		first := reusableBufferFrame(t, 20, 200, "first")
		second := reusableBufferFrame(t, 21, 201, "later")
		if len(first) != len(second) {
			t.Fatal("test frames must have equal encoded lengths")
		}
		receive := append([]byte(nil), first...)
		parsed, _, err := framing.ParseFrame(receive)
		if err != nil {
			t.Fatal(err)
		}
		copy(receive, second)

		msgID, _ := parsed.GetTLV(framing.TLVMessageID)
		payload, _ := parsed.GetTLV(framing.TLVFragmentPayload)
		if binary.BigEndian.Uint32(msgID) != 200 || string(payload) != "first" {
			t.Fatalf("parsed frame aliases reused input: messageID=%d payload=%q", binary.BigEndian.Uint32(msgID), payload)
		}
	})
}
