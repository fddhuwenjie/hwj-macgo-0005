package sequence

import "testing"

func TestWindowBasic(t *testing.T) {
	w := NewWindow(4)
	if w.Observe(10) != StatusNew {
		t.Fatal("expected new")
	}
	if w.Observe(10) != StatusReplay {
		t.Fatal("expected replay")
	}
	if w.Observe(11) != StatusNew {
		t.Fatal("expected new")
	}
	// gap fill
	if w.Observe(9) != StatusNew {
		t.Fatal("expected new for gap")
	}
}

func TestWindowWrapAround(t *testing.T) {
	w := NewWindow(4)
	w.Observe(65534)
	w.Observe(65535)
	w.Observe(0)
	w.Observe(1)
	// now base should be 65535? Actually after 4 obs, base=65534 maybe, window contains 65534,65535,0,1
	if w.Observe(65534) != StatusReplay {
		t.Fatal("expected replay near wrap")
	}
	if w.Observe(2) != StatusNew {
		t.Fatal("expected new")
	}
	// old sequence beyond window
	if w.Observe(65532) != StatusNew { // slide window far
		t.Fatal("expected new after slide")
	}
}
