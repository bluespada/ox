package transcript

import "github.com/bluespada/ranch"

// scroller keeps the transcript scroll offset pinned to the end while the user
// has not scrolled away from it. Unlike components.Follower it releases the
// pin from the offset alone, so a streaming answer whose height changes every
// frame does not re-pin a view the user scrolled up, and it reads the extent
// the virtual list already cached instead of walking every row.
type scroller struct {
	offset  *ranch.Store[int]
	pinned  bool
	written int
	end     int
}

// follow moves the view to the end while pinned and keeps following new
// content. A user scroll away from the end releases the pin until the view is
// back at the end.
func (s *scroller) follow(height, viewport int) {
	end := max(height-viewport, 0)
	observed := s.offset.Get()
	if observed != s.written {
		// Someone other than this scroller moved the view: a wheel scroll,
		// scrollbar drag, a page key, or the engine clamping a shrink or an
		// overscroll. Follow again only when the view is still at the end it
		// was shown before this frame.
		s.pinned = observed >= s.end || observed >= end
		s.written = observed
	}
	if s.pinned && observed != end {
		s.offset.Set(end)
		s.written = end
		observed = end
	}
	if observed == end {
		s.pinned = observed >= end
	}
	s.end = end
}
