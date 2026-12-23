package registry

import "testing"

func TestSlotsReturnsCopyThatCannotBeMutated(t *testing.T) {
	slots := Slots()
	if len(slots) == 0 {
		t.Fatal("Slots() = empty, want every slot")
	}
	slots[0] = "mutated"
	if got := Slots()[0]; got == "mutated" {
		t.Fatal("Slots()[0] = mutated, want the package layout unchanged")
	}
}
