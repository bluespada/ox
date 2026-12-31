package app

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/network"
	"github.com/bluespada/ox/internal/tui"
)

// BenchmarkStartupMeasures how long each service takes to initialize on the
// path to a ready TUI: config load, prompt snapshot, and the event server
// over to the TUI constructor and its first render. TotalToTUI covers the
// whole sequence up to a constructed TUI over a live local connection.
// Numbers are steady-state within one test process; a cold process start
// adds binary load and cold caches on top.
func BenchmarkStartup(b *testing.B) {
	cwd := b.TempDir()

	b.Run("ConfigLoad", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := config.Load(cwd); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("PromptSnapshot", func(b *testing.B) {
		home := system_prompt.UserHome()
		b.ReportAllocs()
		for b.Loop() {
			if _, err := system_prompt.BuildSnapshot(home, cwd); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("WireLocal", func(b *testing.B) {
		app := NewApp(&Options{NoDaemon: true, NoSession: true})
		b.ReportAllocs()
		for b.Loop() {
			conn, err := app.wireLocal()
			if err != nil {
				b.Fatal(err)
			}
			client, err := conn.Dial(context.Background())
			if err != nil {
				conn.Cleanup()
				b.Fatal(err)
			}
			_ = client.Close()
			b.StopTimer()
			conn.Cleanup()
			b.StartTimer()
		}
	})

	b.Run("EventServer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			mem := network.NewMemory()
			listener, err := mem.Listen("ox")
			if err != nil {
				mem.Close()
				b.Fatal(err)
			}
			srv, err := newEventServer(context.Background(), listener, &Options{NoSession: true})
			if err != nil {
				_ = listener.Close()
				mem.Close()
				b.Fatal(err)
			}
			b.StopTimer()
			_ = srv.Shutdown()
			mem.Close()
			b.StartTimer()
		}
	})

	snapshot, err := config.Load(cwd)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("TUINew", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tui.NewTUI(&tui.Options{Config: snapshot, NoSession: true})
		}
	})

	b.Run("FirstRender", func(b *testing.B) {
		screen := tui.NewTUI(&tui.Options{Config: snapshot, NoSession: true})
		b.ReportAllocs()
		for b.Loop() {
			_ = screen.Render()
		}
	})

	b.Run("TotalToTUI", func(b *testing.B) {
		app := NewApp(&Options{NoDaemon: true, NoSession: true})
		b.ReportAllocs()
		for b.Loop() {
			snap, err := config.Load(cwd)
			if err != nil {
				b.Fatal(err)
			}
			conn, err := app.wire(context.Background(), cwd, false, snap)
			if err != nil {
				b.Fatal(err)
			}
			client, err := conn.Dial(context.Background())
			if err != nil {
				conn.Cleanup()
				b.Fatal(err)
			}
			_ = client.Close()
			_ = tui.NewTUI(&tui.Options{Config: snap, Dial: conn.Dial, NoSession: true})
			b.StopTimer()
			conn.Cleanup()
			b.StartTimer()
		}
	})
}
