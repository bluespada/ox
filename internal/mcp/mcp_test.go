package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

func fakeServer(t *testing.T) (*sdkmcp.ClientSession, context.CancelFunc) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fake", Version: "1.0"}, nil)
	sdkmcp.AddTool(server, &sdkmcp.Tool{Name: "echo", Description: "Echo text back"}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct {
		Text string `json:"text" jsonschema:"text to echo"`
	}) (*sdkmcp.CallToolResult, any, error) {
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: in.Text}}}, nil, nil
	})
	sdkmcp.AddTool(server, &sdkmcp.Tool{Name: "search"}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct {
		Query string `json:"query" jsonschema:"search query"`
	}) (*sdkmcp.CallToolResult, any, error) {
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "hits for " + in.Query}}, StructuredContent: map[string]any{"n": 1}}, nil, nil
	})
	sdkmcp.AddTool(server, &sdkmcp.Tool{Name: "boom"}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		return nil, nil, errBoom
	})
	ct, st := sdkmcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = server.Run(ctx, st) }()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ox", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	return session, cancel
}

type boomErr struct{}

func (boomErr) Error() string { return "boom" }

var errBoom = boomErr{}

func TestShouldNameOpcodeWithPrefix(t *testing.T) {
	if got := ToolOpcode("exa", "search"); got != "mcp__exa__search" {
		t.Fatalf("opcode = %q", got)
	}
}

func TestShouldSanitizeServerAndToolWhenNaming(t *testing.T) {
	if got := ToolOpcode("My Server-x", "do thing.now"); got != "mcp__my_server_x__do_thing_now" {
		t.Fatalf("opcode = %q", got)
	}
}

func TestShouldListToolsFromServerWithDeferredDefault(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	cfg := config.MCPServer{Name: "fake", DeferredAll: true}
	tools, err := FunctionsFor(context.Background(), &cfg, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 3 {
		t.Fatalf("tools = %d, want 3", len(tools))
	}
	for _, fn := range tools {
		if !fn.Definition().Deferred {
			t.Fatalf("tool %s not deferred by default", fn.Definition().Name)
		}
	}
}

func TestShouldCallEchoToolThroughAdapter(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	cfg := config.MCPServer{Name: "fake", DeferredAll: true}
	tools, err := FunctionsFor(context.Background(), &cfg, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	var echoFn interface {
		Definition() struct{}
	}
	_ = echoFn
	raw, _ := json.Marshal(map[string]any{"text": "hello"})
	var got any
	for _, fn := range tools {
		if fn.Definition().Name == "mcp__fake__echo" {
			got, err = fn.Call(context.Background(), raw)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello" {
		t.Fatalf("got = %#v, want hello", got)
	}
}

func TestShouldConvertSchemaParamsWhenBuildingTools(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	cfg := config.MCPServer{Name: "fake", DeferredAll: false}
	tools, err := FunctionsFor(context.Background(), &cfg, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range tools {
		if fn.Definition().Name == "mcp__fake__search" {
			def := fn.Definition()
			found := false
			for _, p := range def.Parameters {
				if p.Name == "query" && p.Required && p.Value.Kind == protocol.KindString {
					found = true
				}
			}
			if !found {
				t.Fatalf("params = %+v", def.Parameters)
			}
		}
	}
}

func TestShouldPropagateToolErrorWhenServerFails(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	cfg := config.MCPServer{Name: "fake", DeferredAll: true}
	tools, err := FunctionsFor(context.Background(), &cfg, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range tools {
		if fn.Definition().Name == "mcp__fake__boom" {
			_, err := fn.Call(context.Background(), json.RawMessage("{}"))
			if err == nil {
				t.Fatal("want error")
			}
		}
	}
}

func TestShouldBatchFlushAfterQuietWindow(t *testing.T) {
	b := newBatcher(40*time.Millisecond, 120*time.Millisecond)
	flushed := make(chan int, 4)
	b.onFlush = func(n int) { flushed <- n }
	b.notify()
	select {
	case n := <-flushed:
		if n != 1 {
			t.Fatalf("flushed n=%d", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no flush")
	}
}

func TestShouldNotFlushWhenNoNotify(t *testing.T) {
	b := newBatcher(30*time.Millisecond, 60*time.Millisecond)
	done := make(chan struct{})
	b.onFlush = func(n int) { close(done) }
	select {
	case <-done:
		t.Fatal("flushed without notify")
	case <-time.After(150 * time.Millisecond):
	}
}

func TestShouldCapBatchAtMaxWindow(t *testing.T) {
	b := newBatcher(200*time.Millisecond, 60*time.Millisecond)
	flushed := make(chan int, 4)
	b.onFlush = func(n int) { flushed <- n }
	start := time.Now()
	b.notify()
	time.Sleep(20 * time.Millisecond)
	b.notify()
	select {
	case n := <-flushed:
		if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
			t.Fatalf("flush at %v, want capped near 60ms", elapsed)
		}
		if n != 2 {
			t.Fatalf("n=%d, want 2", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no flush")
	}
	_ = strings.Contains
}
