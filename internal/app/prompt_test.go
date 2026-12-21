package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePromptFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%s) error: %v", filepath.Dir(path), err)
	}
	writeFile(t, path, content)
}

func TestShouldSendSystemPromptWithContextFilesAndSkillsWhenRunningTurn(t *testing.T) {
	server, log := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	writePromptFile(t, filepath.Join(env.home, ".ox", "AGENTS.md"), "Global rules.")
	writePromptFile(t, filepath.Join(env.cwd, "AGENTS.md"), "Project rules.")
	writePromptFile(t, filepath.Join(env.cwd, "CLAUDE.md"), "Claude rules.")
	writePromptFile(t, filepath.Join(env.cwd, "GEMINI.md"), "Gemini rules.")
	skillPath := filepath.Join(env.cwd, ".ox", "skills", "alpha", "SKILL.md")
	writePromptFile(t, skillPath, "---\nname: alpha\ndescription: Alpha skill\n---\n")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	requests := log.all()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	decodeJSON(t, requests[0].body, &body)
	if len(body.Messages) != 2 || body.Messages[0].Role != "system" {
		t.Fatalf("messages = %+v, want system and user", body.Messages)
	}
	system := body.Messages[0].Content
	wantLines := []string{
		"<system>",
		"</system>",
		`<tool name="codemode" call="codemode({code, status, timeoutMs?})">`,
		`<context cwd="` + env.cwd + `">`,
		"provider: test",
		"model: m",
		"effort: high",
		"date: 2026-12-19",
		`<global-context path="` + filepath.Join(env.home, ".ox", "AGENTS.md") + `">`,
		"Global rules.",
		"<project-context>",
		"Project rules.",
		"Claude rules.",
		"Gemini rules.",
		"<skills>",
		"- alpha: Alpha skill (" + skillPath + ")",
	}
	for _, line := range wantLines {
		if !strings.Contains(system, line) {
			t.Errorf("system prompt missing %q:\n%s", line, system)
		}
	}
}

func TestShouldOmitSkillsWhenNoSkillsFlagSet(t *testing.T) {
	server, log := newScriptedServer(t, scriptedResponse{body: completionsSSE})
	env := setupProvider(t, server.URL, "openai-completions")
	writePromptFile(t, filepath.Join(env.cwd, ".ox", "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha skill\n---\n")
	writePromptFile(t, filepath.Join(env.cwd, "AGENTS.md"), "Project rules.")
	var out, errOut bytes.Buffer

	if err := runTest(env, server, Options{NoSkills: true, Prompt: "hi"}, strings.NewReader(""), &out, &errOut, nil); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	decodeJSON(t, log.all()[0].body, &body)
	if len(body.Messages) != 2 || body.Messages[0].Role != "system" {
		t.Fatalf("messages = %+v, want system and user", body.Messages)
	}
	system := body.Messages[0].Content
	if strings.Contains(system, "<skills>") {
		t.Errorf("system prompt contains skills:\n%s", system)
	}
	if !strings.Contains(system, "Project rules.") {
		t.Errorf("system prompt missing project instructions:\n%s", system)
	}
}
