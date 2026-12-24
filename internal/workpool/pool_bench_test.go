package workpool

import (
	"context"
	"testing"
)

func benchPool(b *testing.B, size, reserve int, blocking bool) {
	p := New(Options{Size: size, Reserve: reserve})
	b.Cleanup(func() {
		_ = p.Close(context.Background())
	})
	b.ReportAllocs()
	var wg = make(chan struct{}, 4096)
	b.ResetTimer()
	for b.Loop() {
		done := make(chan error, 1)
		fn := func(context.Context) error {
			done <- nil
			return nil
		}
		if blocking {
			if err := p.SubmitBlocking(context.Background(), fn); err != nil {
				b.Fatalf("SubmitBlocking error: %v", err)
			}
		} else {
			if err := p.Submit(context.Background(), fn); err != nil {
				b.Fatalf("Submit error: %v", err)
			}
		}
		<-done
	}
	_ = wg
}

func BenchmarkPoolSubmitShort(b *testing.B)    { benchPool(b, 8, 2, false) }
func BenchmarkPoolSubmitBlocking(b *testing.B) { benchPool(b, 8, 2, true) }
func BenchmarkPoolSubmitShortParallel(b *testing.B) {
	p := New(Options{Size: 8, Reserve: 2})
	b.Cleanup(func() { _ = p.Close(context.Background()) })
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			done := make(chan struct{}, 1)
			if err := p.Submit(context.Background(), func(context.Context) error {
				done <- struct{}{}
				return nil
			}); err != nil {
				b.Errorf("Submit error: %v", err)
			}
			<-done
		}
	})
}
