package agent

import (
	"context"
	"sync"
	"testing"
)

func TestShouldUseReplacedConfigWhenSetConfigIsCalled(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	tokens := store.ContextTokens()
	c := NewCompactor(CompactionConfig{Enabled: false, KeepRecentTokens: 1}, probe.hooks(tokens*10, 10))

	if c.Due(store) {
		t.Fatal("Due() = true under the disabled config, want false")
	}
	c.SetConfig(CompactionConfig{Enabled: true, TriggerPercent: 1, KeepRecentTokens: 1})

	if !c.Due(store) {
		t.Fatal("Due() = false after enabling the config, want true")
	}
	if got := c.Config(); got.KeepRecentTokens != 1 || got.TriggerPercent != 1 {
		t.Fatalf("Config() = %+v, want the replaced policy", got)
	}
}

func TestShouldRunWithReplacedKeepRecentTokensWhenConfigChangesBeforeRun(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 100000}, probe.hooks(1000, 100))
	c.SetConfig(CompactionConfig{Enabled: true, KeepRecentTokens: 1})

	result, err := c.Run(context.Background(), ReasonManual)

	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.KeptMessages != 1 {
		t.Fatalf("KeptMessages = %d, want 1 from the replaced keepRecentTokens", result.KeptMessages)
	}
}

func TestShouldReadCompactionConfigConcurrentlyWithPolicyUpdates(t *testing.T) {
	probe := &compactionProbe{}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(100000, 1000))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				c.SetConfig(CompactionConfig{Enabled: i%2 == 0, KeepRecentTokens: 1, TriggerPercent: 50})
				c.Due(nil)
				_ = c.Config()
			}
		}()
	}
	wg.Wait()
}
