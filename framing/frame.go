package framing

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
)

const (
	Magic      = "MSEN"
	Version    = 1
	HeaderSize = 20 // 4 magic + 1 version + 1 flags + 2 seq + 8 timestamp + 4 payloadLen
	CRCSize    = 4

	MaxTLVValueLength = 65535
)

const (
	FlagFragment = 0x01
)

const (
	TLVMessageID       = 0x01
	TLVFragmentIndex   = 0x02
	TLVFragmentCount   = 0x03
	TLVFragmentPayload = 0x04
	TLVTotalLength     = 0x05
)

var crcTable = crc32.MakeTable(crc32.Castagnoli)

var (
	ErrBadMagic           = errors.New("framing: bad magic")
	ErrUnsupportedVersion = errors.New("framing: unsupported version")
	ErrBadFlags           = errors.New("framing: bad flags")
	ErrBadPayloadLen      = errors.New("framing: bad payload length")
	ErrBadCRC             = errors.New("framing: bad crc32c")
	ErrBadTLV             = errors.New("framing: bad tlv")
	ErrDuplicateTLV       = errors.New("framing: duplicate tlv")
	ErrTLVLength          = errors.New("framing: tlv length mismatch")
	ErrIncomplete         = errors.New("framing: incomplete frame")
)

type Header struct {
	Magic      [4]byte
	Version    byte
	Flags      byte
	Sequence   uint16
	Timestamp  int64
	PayloadLen uint32
}

type TLV struct {
	Type  byte
	Value []byte
}

type Frame struct {
	Header
	TLVs []TLV
}

func NewFrame(seq uint16, timestamp int64, flags byte, tlvs []TLV) *Frame {
	f := &Frame{
		Header: Header{
			Magic:     [4]byte{'M', 'S', 'E', 'N'},
			Version:   Version,
			Flags:     flags,
			Sequence:  seq,
			Timestamp: timestamp,
		},
		TLVs: tlvs,
	}
	return f
}

func (f *Frame) Marshal() ([]byte, error) {
	payload, err := encodeTLVs(f.TLVs)
	if err != nil {
		return nil, err
	}
	f.PayloadLen = uint32(len(payload))
	buf := make([]byte, HeaderSize+len(payload)+CRCSize)
	copy(buf[0:4], f.Magic[:])
	buf[4] = f.Version
	buf[5] = f.Flags
	binary.BigEndian.PutUint16(buf[6:8], f.Sequence)
	binary.BigEndian.PutUint64(buf[8:16], uint64(f.Timestamp))
	binary.BigEndian.PutUint32(buf[16:20], f.PayloadLen)
	copy(buf[HeaderSize:], payload)
	crc := crc32.Checksum(buf[:HeaderSize+len(payload)], crcTable)
	binary.BigEndian.PutUint32(buf[HeaderSize+len(payload):], crc)
	return buf, nil
}

func ParseFrame(data []byte) (*Frame, int, error) {
	if len(data) < HeaderSize {
		return nil, 0, ErrIncomplete
	}
	f := &Frame{}
	copy(f.Magic[:], data[0:4])
	if string(f.Magic[:]) != Magic {
		return nil, 0, ErrBadMagic
	}
	f.Version = data[4]
	if f.Version != Version {
		return nil, 0, ErrUnsupportedVersion
	}
	f.Flags = data[5]
	if f.Flags & ^byte(FlagFragment) != 0 {
		return nil, 0, ErrBadFlags
	}
	f.Sequence = binary.BigEndian.Uint16(data[6:8])
	f.Timestamp = int64(binary.BigEndian.Uint64(data[8:16]))
	f.PayloadLen = binary.BigEndian.Uint32(data[16:20])
	totalLen := HeaderSize + int(f.PayloadLen) + CRCSize
	if len(data) < totalLen {
		return nil, 0, ErrIncomplete
	}
	expectedCRC := binary.BigEndian.Uint32(data[HeaderSize+int(f.PayloadLen):])
	actualCRC := crc32.Checksum(data[:HeaderSize+int(f.PayloadLen)], crcTable)
	if expectedCRC != actualCRC {
		return nil, 0, ErrBadCRC
	}
	payload := data[HeaderSize : HeaderSize+int(f.PayloadLen)]
	tlvs, err := decodeTLVs(payload)
	if err != nil {
		return nil, 0, err
	}
	f.TLVs = tlvs
	return f, totalLen, nil
}

func (f *Frame) GetTLV(t byte) ([]byte, bool) {
	for _, tlv := range f.TLVs {
		if tlv.Type == t {
			return tlv.Value, true
		}
	}
	return nil, false
}

func encodeTLVs(tlvs []TLV) ([]byte, error) {
	seen := make(map[byte]bool)
	buf := make([]byte, 0, 256)
	for _, tlv := range tlvs {
		if isKnownType(tlv.Type) && seen[tlv.Type] {
			return nil, fmt.Errorf("%w: type 0x%02x", ErrDuplicateTLV, tlv.Type)
		}
		if len(tlv.Value) > MaxTLVValueLength {
			return nil, ErrTLVLength
		}
		if isKnownType(tlv.Type) {
			if err := validateKnownTLV(tlv); err != nil {
				return nil, err
			}
			seen[tlv.Type] = true
		}
		buf = append(buf, tlv.Type)
		var lenBuf [2]byte
		binary.BigEndian.PutUint16(lenBuf[:], uint16(len(tlv.Value)))
		buf = append(buf, lenBuf[:]...)
		buf = append(buf, tlv.Value...)
	}
	return buf, nil
}

func decodeTLVs(data []byte) ([]TLV, error) {
	var tlvs []TLV
	seen := make(map[byte]bool)
	for len(data) > 0 {
		if len(data) < 3 {
			return nil, ErrBadTLV
		}
		t := data[0]
		l := int(binary.BigEndian.Uint16(data[1:3]))
		if len(data) < 3+l {
			return nil, ErrBadTLV
		}
		// Copy the value so the parsed Frame owns its bytes and does not alias
		// the caller's input buffer. Callers may reuse the source slice for the
		// next frame; a parsed frame is a stable snapshot.
		val := make([]byte, l)
		copy(val, data[3:3+l])
		if isKnownType(t) {
			if seen[t] {
				return nil, fmt.Errorf("%w: type 0x%02x", ErrDuplicateTLV, t)
			}
			seen[t] = true
			if err := validateKnownTLV(TLV{Type: t, Value: val}); err != nil {
				return nil, err
			}
		}
		tlvs = append(tlvs, TLV{Type: t, Value: val})
		data = data[3+l:]
	}
	return tlvs, nil
}

func isKnownType(t byte) bool {
	switch t {
	case TLVMessageID, TLVFragmentIndex, TLVFragmentCount, TLVFragmentPayload, TLVTotalLength:
		return true
	}
	return false
}

func validateKnownTLV(tlv TLV) error {
	switch tlv.Type {
	case TLVMessageID:
		if len(tlv.Value) != 4 {
			return fmt.Errorf("%w: MessageID length %d", ErrTLVLength, len(tlv.Value))
		}
	case TLVFragmentIndex:
		if len(tlv.Value) != 2 {
			return fmt.Errorf("%w: FragmentIndex length %d", ErrTLVLength, len(tlv.Value))
		}
	case TLVFragmentCount:
		if len(tlv.Value) != 2 {
			return fmt.Errorf("%w: FragmentCount length %d", ErrTLVLength, len(tlv.Value))
		}
	case TLVTotalLength:
		if len(tlv.Value) != 4 {
			return fmt.Errorf("%w: TotalLength length %d", ErrTLVLength, len(tlv.Value))
		}
	case TLVFragmentPayload:
		// any length ok
	}
	return nil
}
