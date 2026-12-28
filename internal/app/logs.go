package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/network/ipc"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

// streamLogsToHub installs a logger observer that publishes every daemon log
// record on the logs channel. The returned function removes the observer.
func streamLogsToHub(hub *transport.Hub) func() {
	return logger.Observe(func(level, scope, message string) {
		ev := protocol.Envelope{Channel: protocol.ChannelLogs, Topic: protocol.TopicLogLine}
		marshaled := ev.Marshal(protocol.LogLine{
			Time:    time.Now(),
			Level:   level,
			Scope:   scope,
			Message: message,
		})
		hub.Publish(&marshaled)
	})
}

// followDaemonLogs subscribes to the logs channel and prints each record
// until ctx ends.
func followDaemonLogs(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	restoreLogs := logger.Disable()
	defer restoreLogs()
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	conn, err := ipc.New(resolver).Dial(ctx, "")
	if err != nil {
		return fmt.Errorf("app: daemon unreachable: %w", err)
	}
	client := transport.NewClient(conn)
	defer func() { _ = client.Close() }()
	sub, err := client.Subscribe(ctx, protocol.SubscribeRequest{Channel: protocol.ChannelLogs})
	if err != nil {
		return err
	}
	defer sub.Cancel()
	for ev := range sub.C {
		if ev.Topic != protocol.TopicLogLine {
			continue
		}
		var line protocol.LogLine
		if err := ev.Decode(&line); err != nil {
			continue
		}
		fmt.Fprintf(os.Stdout, "%s %-5s %s: %s\n", line.Time.Format("15:04:05.000000"), line.Level, line.Scope, line.Message)
	}
	return nil
}

// printDaemonLogs writes the daemon log file to stdout.
func printDaemonLogs() error {
	restoreLogs := logger.Disable()
	defer restoreLogs()
	resolver, err := resolve.Default()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(resolver.LogFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("app: read daemon log: %w", err)
	}
	_, err = os.Stdout.Write(data)
	return err
}
