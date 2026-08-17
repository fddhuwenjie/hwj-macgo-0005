package stream

import (
	"bytes"
	"errors"
	"sync"

	"github.com/example/marine-telemetry/framing"
)

var ErrResyncLimit = errors.New("stream: resynchronization limit exceeded")

type Option func(*Decoder)

func WithMaxFrameSize(n int) Option {
	return func(d *Decoder) { d.maxFrameSize = n }
}

func WithMaxResync(n int) Option {
	return func(d *Decoder) { d.maxResync = n }
}

type Decoder struct {
	mu           sync.Mutex
	buf          []byte
	maxFrameSize int
	maxResync    int
}

func NewDecoder(opts ...Option) *Decoder {
	d := &Decoder{
		maxFrameSize: 1 << 20,
		maxResync:    64,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

func (d *Decoder) Push(chunk []byte) ([]*framing.Frame, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Append the chunk into a decoder-owned buffer. Never alias the caller's
	// slice: a caller that reuses the same receive buffer for the next read
	// would otherwise overwrite a partial frame retained here between pushes,
	// so a frame split across two reads could never complete.
	d.buf = append(d.buf, chunk...)
	var frames []*framing.Frame
	resyncCount := 0

	for len(d.buf) > 0 {
		magicIdx := bytes.Index(d.buf, []byte(framing.Magic))
		if magicIdx < 0 {
			// no magic; keep only last few bytes that could be partial magic
			keep := len(framing.Magic) - 1
			if len(d.buf) > keep {
				discard := len(d.buf) - keep
				if resyncCount+discard > d.maxResync {
					d.buf = d.buf[discard:]
					return frames, ErrResyncLimit
				}
				resyncCount += discard
				d.buf = d.buf[discard:]
			} else {
				d.buf = d.buf[:0]
			}
			break
		}
		if magicIdx > 0 {
			if resyncCount+magicIdx > d.maxResync {
				d.buf = d.buf[magicIdx:]
				return frames, ErrResyncLimit
			}
			resyncCount += magicIdx
			d.buf = d.buf[magicIdx:]
		}
		// try parse
		f, n, err := framing.ParseFrame(d.buf)
		if err == framing.ErrIncomplete {
			break // wait more data
		}
		if err != nil {
			// bad frame, resync: skip first byte of magic and continue
			resyncCount++
			if resyncCount > d.maxResync {
				return frames, ErrResyncLimit
			}
			d.buf = d.buf[1:]
			continue
		}
		frames = append(frames, f)
		d.buf = d.buf[n:]
		resyncCount = 0
	}
	return frames, nil
}
