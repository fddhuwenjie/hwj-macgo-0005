package reassembly

import (
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/example/marine-telemetry/framing"
	"github.com/example/marine-telemetry/sequence"
)

var (
	ErrInvalidFrame   = errors.New("reassembly: invalid frame")
	ErrMessageInvalid = errors.New("reassembly: message invalid")
	ErrResourceLimit  = errors.New("reassembly: resource limit exceeded")
	ErrMessageExpired = errors.New("reassembly: message expired")
)

type Config struct {
	MaxMessageSize int
	MaxInFlight    int
	MaxMemory      int
	Timeout        time.Duration
	Now            func() time.Time
	WindowSize     int
}

func DefaultConfig() Config {
	return Config{
		MaxMessageSize: 1 << 20,
		MaxInFlight:    128,
		MaxMemory:      4 << 20,
		Timeout:        30 * time.Second,
		Now:            time.Now,
		WindowSize:     256,
	}
}

type Stats struct {
	ReceivedFrames    int
	DeliveredMessages int
	InvalidMessages   int
	TimeoutDrops      int
	ReplayDrops       int
	InFlight          int
	MemoryUsed        int
}

type message struct {
	fragments  map[uint16][]byte
	count      uint16
	totalLen   uint32
	lastUpdate time.Time
	mem        int
}

type Assembler struct {
	mu       sync.Mutex
	cfg      Config
	seqWin   *sequence.Window
	messages map[uint32]*message
	invalid  map[uint32]time.Time
	stats    Stats
}

func NewAssembler(cfg Config) *Assembler {
	if cfg.MaxMessageSize <= 0 {
		cfg.MaxMessageSize = 1 << 20
	}
	if cfg.MaxInFlight <= 0 {
		cfg.MaxInFlight = 128
	}
	if cfg.MaxMemory <= 0 {
		cfg.MaxMemory = 4 << 20
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.WindowSize <= 0 {
		cfg.WindowSize = 256
	}
	return &Assembler{
		cfg:      cfg,
		seqWin:   sequence.NewWindow(cfg.WindowSize),
		messages: make(map[uint32]*message),
		invalid:  make(map[uint32]time.Time),
	}
}

func (a *Assembler) Push(f *framing.Frame) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.cfg.Now()
	a.stats.ReceivedFrames++

	// sequence window check
	if a.seqWin.Observe(f.Sequence) == sequence.StatusReplay {
		a.stats.ReplayDrops++
		return nil, nil
	}

	// parse required TLVs
	msgIDBytes, ok := f.GetTLV(framing.TLVMessageID)
	if !ok || len(msgIDBytes) != 4 {
		return nil, ErrInvalidFrame
	}
	msgID := binary.BigEndian.Uint32(msgIDBytes)

	idxBytes, ok := f.GetTLV(framing.TLVFragmentIndex)
	if !ok || len(idxBytes) != 2 {
		return nil, ErrInvalidFrame
	}
	idx := binary.BigEndian.Uint16(idxBytes)

	countBytes, ok := f.GetTLV(framing.TLVFragmentCount)
	if !ok || len(countBytes) != 2 {
		return nil, ErrInvalidFrame
	}
	count := binary.BigEndian.Uint16(countBytes)

	totalLenBytes, ok := f.GetTLV(framing.TLVTotalLength)
	if !ok || len(totalLenBytes) != 4 {
		return nil, ErrInvalidFrame
	}
	totalLen := binary.BigEndian.Uint32(totalLenBytes)

	payload, ok := f.GetTLV(framing.TLVFragmentPayload)
	if !ok {
		return nil, ErrInvalidFrame
	}

	if totalLen > uint32(a.cfg.MaxMessageSize) || len(payload) > a.cfg.MaxMessageSize {
		return nil, ErrResourceLimit
	}

	// timeout cleanup
	a.cleanupExpired(now)
	if _, invalid := a.invalid[msgID]; invalid {
		return nil, ErrMessageInvalid
	}

	m, exists := a.messages[msgID]
	if !exists {
		// check limits
		if len(a.messages) >= a.cfg.MaxInFlight {
			return nil, ErrResourceLimit
		}
		if a.stats.MemoryUsed+len(payload) > a.cfg.MaxMemory {
			return nil, ErrResourceLimit
		}
		m = &message{
			fragments:  make(map[uint16][]byte),
			count:      count,
			totalLen:   totalLen,
			lastUpdate: now,
		}
		a.messages[msgID] = m
	}

	if m.count != count {
		a.invalidate(msgID, m, now)
		return nil, ErrMessageInvalid
	}
	if m.totalLen != totalLen {
		a.invalidate(msgID, m, now)
		return nil, ErrMessageInvalid
	}
	if idx >= count {
		a.invalidate(msgID, m, now)
		return nil, ErrMessageInvalid
	}

	if old, seen := m.fragments[idx]; seen {
		if string(old) == string(payload) {
			// duplicate identical, idempotent
			m.lastUpdate = now
			return nil, nil
		}
		// conflict
		a.invalidate(msgID, m, now)
		return nil, ErrMessageInvalid
	}

	// add fragment
	m.fragments[idx] = make([]byte, len(payload))
	copy(m.fragments[idx], payload)
	m.mem += len(payload)
	a.stats.MemoryUsed += len(payload)
	m.lastUpdate = now

	// check completion
	if len(m.fragments) == int(count) {
		// sum lengths
		var sum int
		for i := uint16(0); i < count; i++ {
			p, ok := m.fragments[i]
			if !ok {
				return nil, nil // not complete
			}
			sum += len(p)
		}
		if uint32(sum) != totalLen {
			a.invalidate(msgID, m, now)
			return nil, ErrMessageInvalid
		}
		// assemble
		out := make([]byte, 0, sum)
		for i := uint16(0); i < count; i++ {
			out = append(out, m.fragments[i]...)
		}
		delete(a.messages, msgID)
		a.stats.MemoryUsed -= m.mem
		a.stats.DeliveredMessages++
		return out, nil
	}
	return nil, nil
}

func (a *Assembler) cleanupExpired(now time.Time) {
	for id, m := range a.messages {
		if now.Sub(m.lastUpdate) > a.cfg.Timeout {
			delete(a.messages, id)
			a.stats.MemoryUsed -= m.mem
			a.stats.TimeoutDrops++
		}
	}
	for id, invalidAt := range a.invalid {
		if now.Sub(invalidAt) > a.cfg.Timeout {
			delete(a.invalid, id)
		}
	}
}

func (a *Assembler) invalidate(id uint32, m *message, now time.Time) {
	delete(a.messages, id)
	a.stats.MemoryUsed -= m.mem
	a.stats.InvalidMessages++
	a.invalid[id] = now
}

func (a *Assembler) Stats() Stats {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.stats
	// Active-state statistics must reflect what is actually stored right now,
	// not historical frame events or the declared total length. Count the live
	// messages and sum the bytes they are really holding onto.
	s.InFlight = len(a.messages)
	s.MemoryUsed = 0
	for _, m := range a.messages {
		s.MemoryUsed += m.mem
	}
	return s
}
