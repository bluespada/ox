package system_prompt

import (
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/skills"
)

func TestShouldRenderEverySectionWhenBuildingPrompt(t *testing.T) {
	input := Input{
		System: "You are ox.",
		Tools: []ModelTool{{
			Name:        "codemode",
			Call:        "codemode({code, status, timeoutMs})",
			Description: "Execute JavaScript in an embedded QuickJS VM and return the completion value.",
			Guidelines:  []string{"Set timeoutMs for long work."},
		}},
		Functions: []FunctionCall{{
			Name:        "bash",
			Call:        "bash({command, timeoutMs?})",
			Description: "Run a shell command.",
			Example:     `bash({command: "ls", timeoutMs: 5000})`,
			Guidelines:  []string{"Keep commands short."},
		}},
		Environment: Environment{
			CWD:      "/work",
			OS:       "Linux 6.3.9 (x86_64)",
			Shell:    "zsh",
			Provider: "anthropic",
			Model:    "claude-opus-5-5",
			Date:     "2026-12-19",
			GitRoot:  "/repo",
		},
		GlobalContext: []File{{
			Path: "/home/user/.ox/AGENTS.md",
			Body: "Global instructions.",
		}},
		ProjectContext: []File{
			{Path: "/repo/AGENTS.md", Body: "Repo rules."},
			{Path: "/repo/sub/CLAUDE.md", Body: "Claude rules."},
		},
		Skills: []skills.Skill{
			{Name: "beta", Description: "Does beta", Path: "/skills/beta/SKILL.md", ModelInvocation: true},
			{Name: "alpha", Description: "Does alpha", Path: "/skills/alpha/SKILL.md", ModelInvocation: true},
		},
	}

	got := Build(&input)

	want := `<system>
You are ox.
</system>

<tools>
<tool> entries are direct model calls. <available-function-call> entries are async globals inside codemode.
<tool name="codemode" call="codemode({code, status, timeoutMs})">
Execute JavaScript in an embedded QuickJS VM and return the completion value.
- Set timeoutMs for long work.
</tool>
<available-function-call name="bash" call="bash({command, timeoutMs?})">
Run a shell command.
example: bash({command: "ls", timeoutMs: 5000})
</available-function-call>
<function-call-guideline for="bash">
- Keep commands short.
</function-call-guideline>
</tools>

<context cwd="/work">
<environment>
cwd: /work
os: Linux 6.3.9 (x86_64)
shell: zsh
provider: anthropic
model: claude-opus-5-5
date: 2026-12-19
git repository: /repo
</environment>
<global-context path="/home/user/.ox/AGENTS.md">
Global instructions.
</global-context>
<project-context>
<file path="/repo/AGENTS.md">
Repo rules.
</file>
<file path="/repo/sub/CLAUDE.md">
Claude rules.
</file>
</project-context>
<skills>
Instructions the person keeps for particular kinds of task, one file each. Read a file when your task matches its description.
- alpha: Does alpha (/skills/alpha/SKILL.md)
- beta: Does beta (/skills/beta/SKILL.md)
</skills>
</context>
`
	if got != want {
		t.Errorf("Build() =\n%s\nwant:\n%s", got, want)
	}
}

func TestShouldUseEmbeddedSystemWhenSystemEmpty(t *testing.T) {
	got := Build(&Input{})
	want := "<system>\n" + DefaultSystem() + "\n</system>\n"
	if got != want {
		t.Errorf("Build() = %q, want %q", got, want)
	}
}

func TestShouldOmitToolsContextAndSkillsWhenNoDataGiven(t *testing.T) {
	got := Build(&Input{System: "Preamble."})
	if got != "<system>\nPreamble.\n</system>\n" {
		t.Errorf("Build() = %q, want system-only prompt", got)
	}
}

func TestShouldOmitToolsWhenOnlyContextGiven(t *testing.T) {
	got := Build(&Input{System: "S", Environment: Environment{CWD: "/work", Shell: "zsh"}})
	want := `<system>
S
</system>

<context cwd="/work">
<environment>
cwd: /work
shell: zsh
</environment>
</context>
`
	if got != want {
		t.Errorf("Build() =\n%s\nwant:\n%s", got, want)
	}
}

func TestShouldOmitFunctionExampleAndGuidelineWhenEmpty(t *testing.T) {
	got := Build(&Input{
		System: "S",
		Functions: []FunctionCall{{
			Name: "ping",
			Call: "ping()",
		}},
	})
	want := `<system>
S
</system>

<tools>
<tool> entries are direct model calls. <available-function-call> entries are async globals inside codemode.
<available-function-call name="ping" call="ping()">
</available-function-call>
</tools>
`
	if got != want {
		t.Errorf("Build() =\n%s\nwant:\n%s", got, want)
	}
}

func TestShouldRenderContextWithoutCWDWhenEnvironmentCWDEmpty(t *testing.T) {
	got := Build(&Input{
		System: "S",
		Skills: []skills.Skill{{Name: "alpha", Description: "A", Path: "/a/SKILL.md", ModelInvocation: true}},
	})
	want := `<system>
S
</system>

<context>
<skills>
Instructions the person keeps for particular kinds of task, one file each. Read a file when your task matches its description.
- alpha: A (/a/SKILL.md)
</skills>
</context>
`
	if got != want {
		t.Errorf("Build() =\n%s\nwant:\n%s", got, want)
	}
}

func TestShouldDescribeCodemodeToolWhenCodemodeToolRequested(t *testing.T) {
	got := CodemodeModelTool()
	if got.Name != "codemode" || got.Call != "codemode({code, status, timeoutMs?})" {
		t.Errorf("CodemodeTool() = %+v, want codemode call signature", got)
	}
	description := strings.ToLower(got.Description)
	if !strings.Contains(description, "quickjs") || !strings.Contains(description, "vm") {
		t.Errorf("Description = %q, want QuickJS VM mentioned", got.Description)
	}
	if len(got.Guidelines) == 0 {
		t.Error("Guidelines empty, want prompt guidance")
	}
}
