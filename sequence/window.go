package sequence

type Status int

const (
	StatusNew Status = iota
	StatusReplay
)

type Window struct {
	size  int
	slots []bool
	base  uint16
	valid bool
}

func NewWindow(size int) *Window {
	if size <= 0 {
		size = 256
	}
	return &Window{
		size:  size,
		slots: make([]bool, size),
	}
}

func (w *Window) Observe(seq uint16) Status {
	if !w.valid {
		w.base = seq
		w.slots[0] = true
		w.valid = true
		return StatusNew
	}
	d := uint16(seq - w.base) // modulo 2^16
	if int(d) < w.size {
		idx := int(d)
		if w.slots[idx] {
			return StatusReplay
		}
		w.slots[idx] = true
		return StatusNew
	}
	// slide window
	newBase := seq - uint16(w.size-1)
	for i := range w.slots {
		w.slots[i] = false
	}
	w.base = newBase
	w.slots[w.size-1] = true // seq at last position
	return StatusNew
}

func (w *Window) Reset() {
	w.valid = false
	for i := range w.slots {
		w.slots[i] = false
	}
}
