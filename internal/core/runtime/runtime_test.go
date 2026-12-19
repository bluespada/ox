package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/qjs"
)

func testRuntime(t *testing.T, options func() Options) *Runtime {
	t.Helper()
	opts := options()
	rt, err := New(&opts)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(rt.Close)
	return rt
}

func TestShouldReturnNumberTextWhenEvaluatingExpression(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("test.js", `1 + 2`)
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if got != "3" {
		t.Errorf("Eval() = %q, want 3", got)
	}
}

func TestShouldReturnStringVerbatimWhenEvaluatingString(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("test.js", `"hello"`)
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if got != "hello" {
		t.Errorf("Eval() = %q, want hello", got)
	}
}

func TestShouldReturnJSONWhenEvaluatingObject(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("test.js", `({a: 1, b: [true, null]})`)
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if got != `{"a":1,"b":[true,null]}` {
		t.Errorf("Eval() = %q, want {\"a\":1,\"b\":[true,null]}", got)
	}
}

func TestShouldReturnEmptyWhenEvaluatingUndefinedOrNull(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("test.js", `undefined`)
	if err != nil {
		t.Fatalf("Eval(undefined) error = %v", err)
	}
	if got != "" {
		t.Errorf("Eval(undefined) = %q, want empty", got)
	}
	got, err = rt.Eval("test.js", `null`)
	if err != nil {
		t.Fatalf("Eval(null) error = %v", err)
	}
	if got != "" {
		t.Errorf("Eval(null) = %q, want empty", got)
	}
}

func TestShouldKeepGlobalsAcrossEvalCallsInOneRuntime(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	if _, err := rt.Eval("first.js", `globalThis.value = 41`); err != nil {
		t.Fatalf("first Eval() error = %v", err)
	}
	got, err := rt.Eval("second.js", `value + 1`)
	if err != nil {
		t.Fatalf("second Eval() error = %v", err)
	}
	if got != "42" {
		t.Errorf("second Eval() = %q, want 42", got)
	}
}

func TestShouldReturnEvalErrorWhenScriptThrows(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	_, err := rt.Eval("throw.js", `throw new Error("boom")`)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Eval() error = %v, want error containing boom", err)
	}
}

func TestShouldReturnEvalErrorWhenScriptHasSyntaxError(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	if _, err := rt.Eval("syntax.js", `function (`); err == nil {
		t.Fatal("Eval() error = nil, want syntax error")
	}
}

func TestShouldReturnExecutionTimeoutWhenScriptExceedsMaxExecutionTime(t *testing.T) {
	rt := testRuntime(t, func() Options {
		options := DefaultOptions()
		options.MaxExecutionTime = 10
		return options
	})

	_, err := rt.Eval("loop.js", `while (true) {}`)
	if !errors.Is(err, qjs.ErrExecutionTimeout) {
		t.Fatalf("Eval() error = %v, want qjs.ErrExecutionTimeout", err)
	}
}

func TestShouldReturnContextErrorWhenContextAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt := testRuntime(t, func() Options {
		options := DefaultOptions()
		options.Context = ctx
		return options
	})

	_, err := rt.Eval("test.js", `1 + 1`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Eval() error = %v, want context.Canceled", err)
	}
}

func TestShouldReturnClosedErrorWhenEvaluatingClosedRuntime(t *testing.T) {
	options := DefaultOptions()
	rt, err := New(&options)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	rt.Close()
	rt.Close()

	if _, err := rt.Eval("test.js", `1`); !errors.Is(err, ErrClosed) {
		t.Fatalf("Eval() error = %v, want ErrClosed", err)
	}
}

func TestShouldAllowClosingNilRuntime(t *testing.T) {
	var rt *Runtime
	rt.Close()
}
