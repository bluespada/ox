package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

func TestShouldAcceptTopLevelReturnWhenEvaluatingScript(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("return.js", "const a = 2\nreturn a * 2")
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if got != "4" {
		t.Errorf("Eval() = %q, want 4", got)
	}
}

func TestShouldReturnEmptyWhenTopLevelReturnHasNoValue(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("return.js", "return")
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if got != "" {
		t.Errorf("Eval() = %q, want empty", got)
	}
}

func TestShouldStillReportErrorsWhenScriptReturns(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	_, err := rt.Eval("return.js", "throw new Error('boom')\nreturn 1")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Eval() error = %v, want error with boom", err)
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

func TestShouldAllowRedeclaringTopLevelBindingsAcrossEvalCalls(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	if _, err := rt.Eval("first.js", `const value = 1; let other = 2`); err != nil {
		t.Fatalf("first Eval() error = %v", err)
	}
	got, err := rt.Eval("second.js", `const value = 10; let other = 20; value + other`)
	if err != nil {
		t.Fatalf("second Eval() error = %v", err)
	}
	if got != "30" {
		t.Errorf("second Eval() = %q, want 30", got)
	}
}

func TestShouldScopeTopLevelConstToItsCallWhenEvaluating(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	if _, err := rt.Eval("first.js", `const value = 1`); err != nil {
		t.Fatalf("first Eval() error = %v", err)
	}
	got, err := rt.Eval("second.js", `typeof value`)
	if err != nil {
		t.Fatalf("second Eval() error = %v", err)
	}
	if got != "undefined" {
		t.Errorf("second Eval() = %q, want undefined; a const must stay scoped to its call", got)
	}
}

func TestShouldKeepVarAcrossEvalCallsInOneRuntime(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	if _, err := rt.Eval("first.js", `var value = 41`); err != nil {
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
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "throw.js") {
		t.Fatalf("Eval() error = %v, want error with file and boom", err)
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

func TestShouldReturnClosedErrorWhenEvaluatingNilRuntime(t *testing.T) {
	var rt *Runtime

	got, err := rt.Eval("test.js", `1`)
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("Eval() error = %v, want ErrClosed", err)
	}
	if got != "" {
		t.Fatalf("Eval() = %q, want empty", got)
	}
}

func TestShouldReturnEncodeErrorWhenResultCannotBeJSONStringified(t *testing.T) {
	rt := testRuntime(t, DefaultOptions)

	got, err := rt.Eval("cycle.js", `(() => { const a = {}; a.self = a; return a })()`)
	if err == nil || !strings.Contains(err.Error(), "encode result of cycle.js") {
		t.Fatalf("Eval() error = %v, want encode result of cycle.js", err)
	}
	if got != "" {
		t.Fatalf("Eval() = %q, want empty", got)
	}
}

func TestShouldReturnCreateErrorWhenCacheDirIsFile(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache")
	if err := os.WriteFile(cachePath, []byte("file"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	options := DefaultOptions()
	options.DisableBuildCache = false
	options.CacheDir = cachePath

	rt, err := New(&options)
	if err == nil || !strings.Contains(err.Error(), "runtime: create:") {
		t.Fatalf("New() error = %v, want runtime create error", err)
	}
	if rt != nil {
		t.Fatalf("New() runtime = %v, want nil", rt)
	}
}
