package commands

import (
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
)

func TestShouldLookupSlashCommandsByFirstWord(t *testing.T) {
	cases := []struct {
		text  string
		topic protocol.Topic
		args  string
		ok    bool
	}{
		{"/quit", protocol.TopicClientExit, "", true},
		{"/new", protocol.TopicSessionNew, "", true},
		{"/new harder", protocol.TopicSessionNew, "harder", true},
		{"/reload", protocol.TopicReload, "", true},
		{"/model", protocol.TopicModelSet, "", true},
		{"/model openai/gpt", protocol.TopicModelSet, "openai/gpt", true},
		{"/effort", protocol.TopicEffortSet, "", true},
		{"/effort high", protocol.TopicEffortSet, "high", true},
		{"/compact", protocol.TopicCompact, "", true},
		{"/compact focus on api", protocol.TopicCompact, "focus on api", true},
		{"/resume", protocol.TopicSessionsPicker, "", true},
		{"/resume parser", protocol.TopicSessionsPicker, "parser", true},
		{"/unknown", "", "", false},
		{"hello /quit", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range cases {
		invocation, ok := Lookup(tc.text)
		if ok != tc.ok || invocation.Command.Topic != tc.topic || invocation.Args != tc.args {
			t.Errorf("Lookup(%q) = %+v, %v; want topic %q args %q, %v", tc.text, invocation, ok, tc.topic, tc.args, tc.ok)
		}
	}
}

func TestShouldCompleteSlashCommands(t *testing.T) {
	registry := completion.NewRegistry(Source())
	items := registry.Complete(completion.Query{Sigil: completion.SigilCommand, Text: "n"})
	if len(items) != 1 || items[0].Value != "/new" || items[0].Detail != "start a new agent" {
		t.Fatalf("Complete(/n) = %+v, want /new", items)
	}
	all := registry.Complete(completion.Query{Sigil: completion.SigilCommand, Text: ""})
	if len(all) != 8 {
		t.Fatalf("Complete(/) = %+v, want 8 commands", all)
	}
}
