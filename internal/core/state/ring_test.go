package state

import "testing"

func TestShouldReturnMessagesInOrderWhenWrittenAndRead(t *testing.T) {
	r := newRing[int](4)
	for i := 0; i < 4; i++ {
		if !r.write(i) {
			t.Fatalf("write %d reported full", i)
		}
	}
	for want := 0; want < 4; want++ {
		got, ok := r.read()
		if !ok || got != want {
			t.Fatalf("read = %d/%v, want %d/true", got, ok, want)
		}
	}
}

func TestShouldReportFullWhenRingWrapsPastCapacity(t *testing.T) {
	r := newRing[int](2)
	r.write(1)
	r.write(2)

	if r.write(3) {
		t.Fatal("write on full ring = true, want false")
	}
	if got, ok := r.read(); !ok || got != 1 {
		t.Fatalf("read = %d/%v, want 1/true", got, ok)
	}
	if !r.write(3) {
		t.Fatal("write after one read = false, want true")
	}
	if got, ok := r.read(); !ok || got != 2 {
		t.Fatalf("second read = %d/%v, want 2/true", got, ok)
	}
	if got, ok := r.read(); !ok || got != 3 {
		t.Fatalf("third read = %d/%v, want 3/true", got, ok)
	}
}

func TestShouldReportEmptyWhenReadOnEmptyRing(t *testing.T) {
	r := newRing[string](4)

	if got, ok := r.read(); ok || got != "" {
		t.Fatalf("read = %q/%v, want empty/false", got, ok)
	}
}

func TestShouldRoundCapacityUpToPowerOfTwo(t *testing.T) {
	r := newRing[int](3)

	if len(r.cells) != 4 {
		t.Errorf("len(cells) = %d, want 4", len(r.cells))
	}
}

func TestShouldReleasePointerWhenSlotIsRead(t *testing.T) {
	r := newRing[*int](2)
	value := 7
	r.write(&value)
	r.read()

	if got := r.cells[0].msg; got != nil {
		t.Errorf("slot msg = %v, want nil so the pointer is not retained", got)
	}
}
