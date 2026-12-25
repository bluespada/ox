package runtime

import (
	"errors"
	"sync"
	"testing"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
)

func TestShouldReturnRegisteredSpecWhenLookupAfterRegister(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(schemaruntime.Spec{Kind: "widget", TypeScript: "Widget"}); err != nil {
		t.Fatalf("Register error = %v", err)
	}
	spec, ok := r.Lookup("widget")
	if !ok {
		t.Fatal("Lookup(widget) ok = false, want true")
	}
	if spec.TypeScript != "Widget" {
		t.Errorf("TypeScript = %q, want Widget", spec.TypeScript)
	}
}

func TestShouldReplaceSpecWhenSameKindRegisteredTwice(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(schemaruntime.Spec{Kind: "widget", TypeScript: "Widget"})
	_ = r.Register(schemaruntime.Spec{Kind: "widget", TypeScript: "Gadget"})
	spec, _ := r.Lookup("widget")
	if spec.TypeScript != "Gadget" {
		t.Errorf("TypeScript = %q, want Gadget (last registration wins)", spec.TypeScript)
	}
}

func TestShouldReturnFalseWhenLookupMissingKind(t *testing.T) {
	r := NewRegistry()
	if _, ok := r.Lookup("nope"); ok {
		t.Error("Lookup(nope) ok = true, want false")
	}
}

func TestShouldExposeEveryKindWhenKindsRead(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(schemaruntime.Spec{Kind: "widget", TypeScript: "Widget"})
	_ = r.Register(schemaruntime.Spec{Kind: "gadget", TypeScript: "Gadget"})
	kinds := r.Kinds()
	if len(kinds) != 2 {
		t.Fatalf("Kinds() len = %d, want 2", len(kinds))
	}
}

func TestShouldAllowConcurrentRegisterAndLookupWithoutRace(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(schemaruntime.Spec{Kind: "seed", TypeScript: "Seed"})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 200 {
			_ = r.Register(schemaruntime.Spec{Kind: "widget", TypeScript: "Widget" + string(rune('a'+i%26))})
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			_, _ = r.Lookup("widget")
			_ = r.Kinds()
		}
	}()
	wg.Wait()
}

var _ = errors.Is
