package reassembly

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/example/marine-telemetry/framing"
)

func makeFragmentFrame(t *testing.T, seq uint16, msgID uint32, idx, count uint16, payload []byte, totalLen uint32) *framing.Frame {
	tlvs := []framing.TLV{
		{Type: framing.TLVMessageID, Value: make([]byte, 4)},
		{Type: framing.TLVFragmentIndex, Value: make([]byte, 2)},
		{Type: framing.TLVFragmentCount, Value: make([]byte, 2)},
		{Type: framing.TLVFragmentPayload, Value: payload},
		{Type: framing.TLVTotalLength, Value: make([]byte, 4)},
	}
	binary.BigEndian.PutUint32(tlvs[0].Value, msgID)
	binary.BigEndian.PutUint16(tlvs[1].Value, idx)
	binary.BigEndian.PutUint16(tlvs[2].Value, count)
	binary.BigEndian.PutUint32(tlvs[4].Value, totalLen)
	return framing.NewFrame(seq, time.Now().UnixNano(), framing.FlagFragment, tlvs)
}

func TestAssemblerNormalDelivery(t *testing.T) {
	cfg := DefaultConfig()
	asm := NewAssembler(cfg)
	// message with 3 fragments: "hello", " ", "world" total len 11
	parts := [][]byte{[]byte("hello"), []byte(" "), []byte("world")}
	total := 11
	// send in reverse order
	for i := 2; i >= 0; i-- {
		f := makeFragmentFrame(t, uint16(i), 1, uint16(i), 3, parts[i], uint32(total))
		msg, err := asm.Push(f)
		if err != nil {
			t.Fatal(err)
		}
		if i != 0 && msg != nil {
			t.Fatal("delivered too early")
		}
		if i == 0 && msg == nil {
			t.Fatal("expected delivery")
		}
	}
	// verify stats
	st := asm.Stats()
	if st.DeliveredMessages != 1 || st.InFlight != 0 {
		t.Fatalf("bad stats: %+v", st)
	}
}

func TestAssemblerDuplicateIdempotent(t *testing.T) {
	asm := NewAssembler(DefaultConfig())
	f1 := makeFragmentFrame(t, 10, 2, 0, 2, []byte("abc"), 5)
	f1dup := makeFragmentFrame(t, 11, 2, 0, 2, []byte("abc"), 5)
	f2 := makeFragmentFrame(t, 12, 2, 1, 2, []byte("de"), 5)
	if _, err := asm.Push(f1); err != nil {
		t.Fatal(err)
	}
	if _, err := asm.Push(f1dup); err != nil {
		t.Fatal(err)
	}
	msg, err := asm.Push(f2)
	if err != nil {
		t.Fatal(err)
	}
	if string(msg) != "abcde" {
		t.Fatalf("message %s", msg)
	}
}

func TestAssemblerContentConflictInvalidates(t *testing.T) {
	asm := NewAssembler(DefaultConfig())
	f1 := makeFragmentFrame(t, 20, 3, 0, 2, []byte("abc"), 5)
	f1conflict := makeFragmentFrame(t, 21, 3, 0, 2, []byte("xyz"), 5)
	f2 := makeFragmentFrame(t, 22, 3, 1, 2, []byte("de"), 5)
	asm.Push(f1)
	_, err := asm.Push(f1conflict)
	if err != ErrMessageInvalid {
		t.Fatalf("expected ErrMessageInvalid, got %v", err)
	}
	// now message invalid, further fragments rejected
	_, err = asm.Push(f2)
	if err != ErrMessageInvalid {
		t.Fatalf("expected ErrMessageInvalid after conflict, got %v", err)
	}
}

func TestAssemblerTotalLengthMismatchInvalidates(t *testing.T) {
	asm := NewAssembler(DefaultConfig())
	f1 := makeFragmentFrame(t, 30, 4, 0, 2, []byte("abc"), 4) // wrong total (should be 5)
	f2 := makeFragmentFrame(t, 31, 4, 1, 2, []byte("de"), 5)
	asm.Push(f1)
	_, err := asm.Push(f2)
	if err != ErrMessageInvalid {
		t.Fatalf("expected ErrMessageInvalid, got %v", err)
	}
}

func TestAssemblerTimeoutCleanup(t *testing.T) {
	now := time.Now()
	cfg := DefaultConfig()
	cfg.Now = func() time.Time { return now }
	cfg.Timeout = 10 * time.Second
	asm := NewAssembler(cfg)
	f1 := makeFragmentFrame(t, 40, 5, 0, 2, []byte("a"), 2)
	asm.Push(f1)
	st := asm.Stats()
	if st.InFlight != 1 {
		t.Fatal("expected in flight")
	}
	// advance time past timeout
	now = now.Add(11 * time.Second)
	// trigger cleanup by pushing another frame
	f2 := makeFragmentFrame(t, 41, 6, 0, 2, []byte("b"), 2)
	asm.Push(f2)
	st = asm.Stats()
	if st.TimeoutDrops != 1 || st.InFlight != 1 {
		t.Fatalf("timeout cleanup failed: %+v", st)
	}
}

func TestAssemblerReplayIgnored(t *testing.T) {
	asm := NewAssembler(DefaultConfig())
	f := makeFragmentFrame(t, 50, 7, 0, 2, []byte("x"), 2)
	asm.Push(f)
	// replay same sequence
	f2 := makeFragmentFrame(t, 50, 7, 0, 2, []byte("y"), 2) // content differs but sequence replay
	msg, err := asm.Push(f2)
	if err != nil {
		t.Fatal(err)
	}
	if msg != nil {
		t.Fatal("replay should be ignored")
	}
	st := asm.Stats()
	if st.ReplayDrops != 1 {
		t.Fatalf("replay not counted: %+v", st)
	}
}

func TestAssemblerConflictReleasesMemoryForAnotherMessage(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxMemory = 6
	cfg.MaxMessageSize = 16
	asm := NewAssembler(cfg)

	first := makeFragmentFrame(t, 100, 1001, 0, 2, []byte("abcd"), 6)
	conflict := makeFragmentFrame(t, 101, 1001, 0, 2, []byte("wxyz"), 6)
	if _, err := asm.Push(first); err != nil {
		t.Fatal(err)
	}
	if _, err := asm.Push(conflict); err != ErrMessageInvalid {
		t.Fatalf("expected conflicting message to be invalidated, got %v", err)
	}

	otherFirst := makeFragmentFrame(t, 102, 2002, 0, 2, []byte("abc"), 6)
	otherLast := makeFragmentFrame(t, 103, 2002, 1, 2, []byte("def"), 6)
	if _, err := asm.Push(otherFirst); err != nil {
		t.Fatalf("unrelated message rejected after conflict cleanup: %v; stats=%+v", err, asm.Stats())
	}
	message, err := asm.Push(otherLast)
	if err != nil {
		t.Fatal(err)
	}
	if string(message) != "abcdef" {
		t.Fatalf("unexpected assembled payload %q", message)
	}
	stats := asm.Stats()
	if stats.MemoryUsed != 0 || stats.InFlight != 0 || stats.InvalidMessages != 1 || stats.DeliveredMessages != 1 {
		t.Fatalf("resource accounting did not recover: %+v", stats)
	}
}
