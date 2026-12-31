package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldMarkAToolRowCanceledWhenItsCallWasCanceled(t *testing.T) {
	pane := New()
	pane.StartTool("shell", "sleep 60")
	pane.CancelTool("shell")

	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 10})
	defer h.Close()

	if !h.WaitText("• Shell canceled") {
		t.Fatalf("screen = %q, want the canceled suffix on the tool row", h.Text())
	}
}

func TestShouldStopPulseOnTheToolRowWhenItsCallWasCanceled(t *testing.T) {
	pane := New()
	pane.StartTool("shell", "sleep 60")
	pane.CancelTool("shell")

	items := pane.Snapshot()
	if len(items) != 1 || items[0].Running || !items[0].Canceled || items[0].Failed {
		t.Fatalf("items = %+v, want a finished canceled non-failed tool row", items)
	}
}

func TestShouldNotMarkAnUnrelatedToolRowCanceledWhenCancelNamesAnotherTool(t *testing.T) {
	pane := New()
	pane.StartTool("shell", "ls")
	pane.CancelTool("read")

	items := pane.Snapshot()
	if len(items) != 1 || !items[0].Running || items[0].Canceled {
		t.Fatalf("items = %+v, want the shell row still running and not canceled", items)
	}
}

func TestShouldLeaveAFinishedToolRowAloneWhenCancelArrivesLate(t *testing.T) {
	pane := New()
	pane.StartTool("shell", "ls")
	pane.FinishTool("shell", "ok", "", 0)
	pane.CancelTool("shell")

	items := pane.Snapshot()
	if len(items) != 1 || items[0].Running || items[0].Canceled || items[0].Failed {
		t.Fatalf("items = %+v, want the finished shell row untouched by a late cancel", items)
	}
}
