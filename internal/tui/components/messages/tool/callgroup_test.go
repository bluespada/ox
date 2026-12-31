package tool

import "testing"

func TestShouldCountAddedLinesForWriteCallDiff(t *testing.T) {
	added, removed, ok := callDiff("write", `{"path":"a","content":"one\ntwo"}`)
	if !ok || added != 2 || removed != 0 {
		t.Fatalf("callDiff(write) = %d/%d/%v, want 2/0/true", added, removed, ok)
	}
}

func TestShouldCountReplacedAndAddedLinesForEditCallDiff(t *testing.T) {
	added, removed, ok := callDiff("edit", `{"path":"a","oldText":"old","newText":"new\nextra"}`)
	if !ok || added != 2 || removed != 1 {
		t.Fatalf("callDiff(edit) = %d/%d/%v, want 2/1/true", added, removed, ok)
	}
}

func TestShouldCountPatchLinesForEditPatchCallDiff(t *testing.T) {
	patch := "--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new"
	added, removed, ok := callDiff("edit_patch", `{"path":"a","patch":"--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new"}`)
	if !ok || added != 1 || removed != 1 {
		t.Fatalf("callDiff(edit_patch) = %d/%d/%v, want 1/1/true (patch %q)", added, removed, ok, patch)
	}
}

func TestShouldReportNoDiffForAToolThatChangesNoFile(t *testing.T) {
	if _, _, ok := callDiff("shell", `{"command":"ls"}`); ok {
		t.Fatal("callDiff(shell) ok = true, want false")
	}
}

func TestShouldFormatDurationsInMillisecondsUnderASecond(t *testing.T) {
	if got := FormatDuration(30); got != "30ms" {
		t.Fatalf("FormatDuration(30) = %q, want 30ms", got)
	}
	if got := FormatDuration(1500); got != "1.5s" {
		t.Fatalf("FormatDuration(1500) = %q, want 1.5s", got)
	}
}
