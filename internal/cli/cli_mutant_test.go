package cli

import (
	"bytes"
	"context"
	"testing"
)

func TestShouldParseLongFlagWithEqualsValueWhenGiven(t *testing.T) {
	got, _ := runWith(t, []string{"--model=openai/gpt", "--prompt=hi"})

	if got.Model != "openai/gpt" {
		t.Errorf("Model = %q, want openai/gpt", got.Model)
	}
	if got.Prompt != "hi" {
		t.Errorf("Prompt = %q, want hi", got.Prompt)
	}
}

func TestShouldParseShortFlagWithEqualsValueWhenGiven(t *testing.T) {
	got, _ := runWith(t, []string{"-m=openai/gpt"})

	if got.Model != "openai/gpt" {
		t.Errorf("Model = %q, want openai/gpt", got.Model)
	}
}

func TestShouldOverrideEarlierBoolFlagWhenLongFlagGivenFalse(t *testing.T) {
	got, _ := runWith(t, []string{"-n", "--no-session=false"})

	if got.NoSession {
		t.Errorf("NoSession = true, want false")
	}
}

func TestShouldReturnErrorWhenLongFlagMissingValue(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"--model"})
	cmd.SetOut(&bytes.Buffer{})

	err := cmd.ExecuteContext(context.Background())
	if err == nil || err.Error() != "flag --model needs a value" {
		t.Errorf("Execute error = %v, want flag --model needs a value", err)
	}
}

func TestShouldReturnErrorWhenShortFlagMissingValue(t *testing.T) {
	cmd := New("dev", nil)
	cmd.SetArgs([]string{"-m"})
	cmd.SetOut(&bytes.Buffer{})

	err := cmd.ExecuteContext(context.Background())
	if err == nil || err.Error() != "flag -m needs a value" {
		t.Errorf("Execute error = %v, want flag -m needs a value", err)
	}
}

func TestShouldPreferPromptFlagOverPositionalWhenBothPresent(t *testing.T) {
	got, args := runWith(t, []string{"positional", "--prompt", "flag"})

	if got.Prompt != "flag" {
		t.Errorf("Prompt = %q, want flag", got.Prompt)
	}
	if len(args) != 1 || args[0] != "positional" {
		t.Errorf("positional args = %q, want [positional]", args)
	}
}
