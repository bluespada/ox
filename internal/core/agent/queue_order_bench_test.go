package agent

import "testing"

func BenchmarkOrderedQueueEnqueuePop(b *testing.B) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	b.ReportAllocs()
	for b.Loop() {
		if err := q.Enqueue("msg", ModeSteer); err != nil {
			b.Fatalf("Enqueue error: %v", err)
		}
		if _, ok := q.PopNext(); !ok {
			b.Fatal("PopNext returned empty")
		}
	}
}

func BenchmarkOrderedQueueEnqueueParallel(b *testing.B) {
	q := NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = q.Enqueue("msg", ModeFollowUp)
			q.Len()
			q.PopNext()
		}
	})
}
