package app

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldStreamLogRecordsOnLogsChannel(t *testing.T) {
	previous := logger.GetLevel()
	logger.SetLevel(logger.LevelInfo)
	t.Cleanup(func() { logger.SetLevel(previous) })
	hub := transport.New()
	defer hub.Close()
	stop := streamLogsToHub(hub)
	defer stop()
	ch, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelLogs})
	defer cancel()
	logger.NewScope("test/scope").Infof("hello %d", 7)
	select {
	case ev := <-ch:
		if ev.Topic != protocol.TopicLogLine {
			t.Fatalf("topic = %q, want %q", ev.Topic, protocol.TopicLogLine)
		}
		var line protocol.LogLine
		if err := ev.Decode(&line); err != nil {
			t.Fatalf("Decode() error = %v", err)
		}
		if line.Level != "INFO" || line.Scope != "test/scope" || line.Message != "hello 7" {
			t.Fatalf("line = %+v", line)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for log record")
	}
}
