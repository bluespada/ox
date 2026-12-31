package mcp

import (
	"sync/atomic"
	"time"
)

// batcher coalesces arrivals: flush after quietMs without a new arrival,
// capped at maxMs from the first arrival of the batch. No goroutine runs
// until the first notify; flush fires onFlush on the timer goroutine.
type batcher struct {
	quiet     time.Duration
	maxWindow time.Duration
	onFlush   func(n int)
	count     atomic.Int64
	gen       atomic.Uint64
}

func newBatcher(quiet, maxWindow time.Duration) *batcher {
	return &batcher{quiet: quiet, maxWindow: maxWindow}
}

func (b *batcher) notify() {
	n := b.count.Add(1)
	g := b.gen.Load()
	if n == 1 {
		b.gen.Add(1)
		g = b.gen.Load()
		go b.run(g)
	}
	_ = g
}

func (b *batcher) run(gen uint64) {
	start := time.Now()
	for {
		remainingQuiet := b.quiet
		if left := b.maxWindow - time.Since(start); left < remainingQuiet {
			remainingQuiet = left
		}
		if remainingQuiet <= 0 {
			break
		}
		before := b.count.Load()
		time.Sleep(remainingQuiet)
		if b.count.Load() == before {
			break
		}
		if time.Since(start) >= b.maxWindow {
			break
		}
	}
	if b.gen.Load() != gen {
		return
	}
	n := b.count.Swap(0)
	logScope.Debugf("batch flush arrivals=%d", int(n))
	if n > 0 && b.onFlush != nil {
		b.onFlush(int(n))
	}
}
