package transcript

import (
	"testing"

	"github.com/bluespada/ranch"
)

func TestShouldFollowEndWhenContentGrowsWhilePinned(t *testing.T) {
	offset := ranch.NewStore(0)
	s := scroller{offset: offset, pinned: true}
	s.follow(30, 10)
	if got := offset.Get(); got != 20 {
		t.Fatalf("offset = %d, want 20", got)
	}
	s.follow(48, 10)
	if got := offset.Get(); got != 38 {
		t.Fatalf("offset = %d, want 38 after growth", got)
	}
}

func TestShouldKeepScrollWhenUserScrollsUpWhileContentGrows(t *testing.T) {
	offset := ranch.NewStore(0)
	s := scroller{offset: offset, pinned: true}
	s.follow(40, 10)
	offset.Set(10) // wheel scroll up mid-stream
	s.follow(44, 10)
	if got := offset.Get(); got != 10 {
		t.Fatalf("offset = %d, want 10 kept while released", got)
	}
	s.follow(60, 10)
	if got := offset.Get(); got != 10 {
		t.Fatalf("offset = %d, want 10 kept as content keeps growing", got)
	}
}

func TestShouldResumeFollowingWhenUserReturnsToEnd(t *testing.T) {
	offset := ranch.NewStore(0)
	s := scroller{offset: offset, pinned: true}
	s.follow(40, 10)
	offset.Set(5)
	s.follow(40, 10)
	offset.Set(30) // user scrolls back to the end
	s.follow(40, 10)
	s.follow(52, 10)
	if got := offset.Get(); got != 42 {
		t.Fatalf("offset = %d, want 42 after returning to the end", got)
	}
}

func TestShouldKeepScrollWhenContentShrinksWhileReleased(t *testing.T) {
	offset := ranch.NewStore(0)
	s := scroller{offset: offset, pinned: true}
	s.follow(40, 10)
	offset.Set(5)
	s.follow(40, 10)
	s.follow(35, 10)
	if got := offset.Get(); got != 5 {
		t.Fatalf("offset = %d, want 5 kept when content shrinks above it", got)
	}
}
