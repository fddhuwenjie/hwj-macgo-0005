package framing

import (
	"testing"
)

func makeTestFrame(t *testing.T, seq uint16, flags byte, tlvs []TLV) []byte {
	f := NewFrame(seq, 1234567890, flags, tlvs)
	data, err := f.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFrameRoundTrip(t *testing.T) {
	tlvs := []TLV{
		{Type: TLVMessageID, Value: []byte{0, 0, 0, 1}},
		{Type: TLVFragmentIndex, Value: []byte{0, 0}},
		{Type: TLVFragmentCount, Value: []byte{0, 2}},
		{Type: TLVFragmentPayload, Value: []byte("hello")},
		{Type: TLVTotalLength, Value: []byte{0, 0, 0, 10}},
	}
	data := makeTestFrame(t, 100, FlagFragment, tlvs)
	f, n, err := ParseFrame(data)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(data) {
		t.Fatalf("consumed %d want %d", n, len(data))
	}
	if f.Sequence != 100 || f.Flags != FlagFragment {
		t.Fatal("header mismatch")
	}
	if len(f.TLVs) != 5 {
		t.Fatalf("tlv count %d", len(f.TLVs))
	}
}

func TestParseFrameBadCRC(t *testing.T) {
	tlvs := []TLV{{Type: TLVFragmentPayload, Value: []byte("x")}}
	data := makeTestFrame(t, 1, 0, tlvs)
	data[len(data)-1] ^= 0xff
	_, _, err := ParseFrame(data)
	if err != ErrBadCRC {
		t.Fatalf("err %v want ErrBadCRC", err)
	}
}

func TestTLVDuplicateKnown(t *testing.T) {
	tlvs := []TLV{
		{Type: TLVMessageID, Value: []byte{0, 0, 0, 1}},
		{Type: TLVMessageID, Value: []byte{0, 0, 0, 2}},
	}
	_, err := encodeTLVs(tlvs)
	if err == nil {
		t.Fatal("expected duplicate error")
	}
}

func TestTLVLengthValidation(t *testing.T) {
	tlvs := []TLV{{Type: TLVMessageID, Value: []byte{1, 2, 3}}} // wrong length
	_, err := encodeTLVs(tlvs)
	if err == nil {
		t.Fatal("expected length error")
	}
}

func TestUnknownTLVPreserved(t *testing.T) {
	tlvs := []TLV{
		{Type: 0xAB, Value: []byte{1, 2, 3}},
		{Type: TLVFragmentPayload, Value: []byte("ok")},
	}
	data := makeTestFrame(t, 7, 0, tlvs)
	f, _, err := ParseFrame(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.TLVs) != 2 {
		t.Fatalf("tlv count %d", len(f.TLVs))
	}
	if f.TLVs[0].Type != 0xAB || string(f.TLVs[0].Value) != string([]byte{1, 2, 3}) {
		t.Fatal("unknown tlv not preserved")
	}
}
