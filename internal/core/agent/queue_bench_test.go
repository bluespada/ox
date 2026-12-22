package agent

import "testing"

func BenchmarkQueueEnqueueAndDrain(b *testing.B) {
	q := NewQueue(QueueOneAtATime, 0, 0, 0)
	b.ReportAllocs()
	for b.Loop() {
		_ = q.Enqueue("message")
		_ = q.Drain()
	}
}

func BenchmarkQueueEnqueueBatch(b *testing.B) {
	q := NewQueue(QueueAll, 0, 0, 0)
	b.ReportAllocs()
	for b.Loop() {
		for i := 0; i < 64; i++ {
			_ = q.Enqueue("message")
		}
		_ = q.Drain()
	}
}

func BenchmarkQueueEnqueueParallel(b *testing.B) {
	q := NewQueue(QueueAll, 0, 0, 0)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = q.Enqueue("message")
			if q.Len() > 32 {
				_ = q.Drain()
			}
		}
	})
}

func BenchmarkQueueDequeueLast(b *testing.B) {
	q := NewQueue(QueueAll, 0, 0, 0)
	b.ReportAllocs()
	for b.Loop() {
		_ = q.Enqueue("message")
		_, _ = q.DequeueLast()
	}
}
