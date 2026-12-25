package runtime

import (
	"context"
	"testing"
)

// benchTask is a pointer task so the benchmark measures only the pool's
// submit path, not a per-iteration closure or channel allocation.
type benchTask struct {
	done chan struct{}
}

func (t *benchTask) Run(context.Context) error {
	t.done <- struct{}{}
	return nil
}

func benchPool(b *testing.B, size, reserve int, blocking bool) {
	p := NewPool(PoolOptions{Size: size, Reserve: reserve})
	b.Cleanup(func() { _ = p.Close(context.Background()) })
	done := make(chan struct{}, 1)
	task := &benchTask{done: done}
	job := &PoolJob{Task: task}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if blocking {
			if err := p.SubmitBlocking(context.Background(), job); err != nil {
				b.Fatalf("SubmitBlocking error: %v", err)
			}
		} else {
			if err := p.Submit(context.Background(), job); err != nil {
				b.Fatalf("Submit error: %v", err)
			}
		}
		<-done
	}
}

func BenchmarkPoolSubmitShort(b *testing.B)    { benchPool(b, 8, 2, false) }
func BenchmarkPoolSubmitBlocking(b *testing.B) { benchPool(b, 8, 2, true) }
func BenchmarkPoolSubmitShortParallel(b *testing.B) {
	p := NewPool(PoolOptions{Size: 8, Reserve: 2})
	b.Cleanup(func() { _ = p.Close(context.Background()) })
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		done := make(chan struct{}, 1)
		task := &benchTask{done: done}
		job := &PoolJob{Task: task}
		for pb.Next() {
			if err := p.Submit(context.Background(), job); err != nil {
				b.Errorf("Submit error: %v", err)
			}
			<-done
		}
	})
}
