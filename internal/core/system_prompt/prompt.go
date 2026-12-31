// Package system_prompt builds the model-facing system prompt.
package system_prompt

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/runtime"
)

//go:embed SYSTEM.md
var defaultSystem string

// MaxContextFileChars caps each instruction file included in the prompt.
const MaxContextFileChars = 40000

// File is one instruction file included verbatim in the prompt.
type File struct {
	Path string
	Body string
}

// Environment is the session environment block.
type Environment struct {
	CWD      string
	OS       string
	Shell    string
	Provider string
	Model    string
	Date     string
	GitRoot  string
}

// ModelTool describes one model-facing tool call.
type ModelTool struct {
	Name        string
	Call        string
	Description string
	Guidelines  []string
}

// FunctionCall describes one opcode callable from inside codemode.
type FunctionCall struct {
	Name        string
	Call        string
	Description string
	Example     string
	Guidelines  []string
}

// Input is everything the prompt builder renders.
type Input struct {
	System         string
	Tools          []ModelTool
	Functions      []FunctionCall
	Environment    Environment
	GlobalContext  []File
	ProjectContext []File
	Skills         []skills.Skill
	// SharedRuntime warns the model that codemode borrows state shared
	// with other daemon sessions in this cwd.
	SharedRuntime bool
}

// DefaultSystem returns the embedded SYSTEM.md preamble.
func DefaultSystem() string { return strings.TrimSpace(defaultSystem) }

// CodemodeModelTool returns the tools entry for codemode.
func CodemodeModelTool() ModelTool {
	return ModelTool{
		Name:        runtime.CodemodeName,
		Call:        runtime.CodemodeCall,
		Description: runtime.CodemodeDescription,
		Guidelines: []string{
			"Set timeoutMs when code may run long. Omit it for the configured limit. A timeout resets the VM. It clears globalThis.",
			"Functions listed under <available-function-call> are async and return promises. Await every call and catch rejected promises to continue after an error.",
			"Batch related work in one call. Invoke several functions, branch, loop, and aggregate results in code.",
			"Run independent calls in parallel. Wrap them in Promise.all. Do not await them one by one. Sequential awaits run one at a time.",
			"Guard parallel batches with try/catch. One rejected call rejects Promise.all. Catch it so the other results survive.",
			"Use Promise.allSettled for batches that may partly fail. Successful results stay. Read status, value, and reason per item.",
			"Map items to calls, then Promise.all the array. Use items.map(i => fn(i)). Do not loop with await for independent items.",
			"Split large parallel batches. Run 5 to 10 calls at a time. Too many parallel calls overload the tool.",
			"Trim results before you return them. Pick fields. Use slice, map, and filter. Return a small summary. Do not return raw large results.",
			"Validate inputs in code before expensive calls. Check empty values. Check oversized arrays. Fail fast.",
			"Store needed results on globalThis within the turn. Later calls in the same turn reuse them. Do not call the tool again.",
			"Return an object from the script. Return no object and the call fails. The tool result holds your object under result. It also holds each nested call under calls.",
			"Put the data the next step needs in the returned object. Do not describe it in prose.",
		},
	}
}

// Build renders the system prompt from its sections, omitting empty ones.
func Build(input *Input) string {
	var blocks []string
	system := strings.TrimSpace(input.System)
	if system == "" {
		system = DefaultSystem()
	}
	if system != "" {
		blocks = append(blocks, "<system>\n"+system+"\n</system>")
	}
	if tools := renderTools(input.Tools, input.Functions); tools != "" {
		blocks = append(blocks, tools)
	}
	if input.SharedRuntime {
		blocks = append(blocks, "<shared-runtime>\nYour codemode borrows a shared runtime from the daemon: other sessions in this working directory use the same connections, so stateful tool state (an open page, a running process, a cursor) can change between your calls. Re-check current state before relying on an earlier observation.\n</shared-runtime>")
	}
	if context := renderContext(input); context != "" {
		blocks = append(blocks, context)
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func renderTools(tools []ModelTool, functions []FunctionCall) string {
	if len(tools) == 0 && len(functions) == 0 {
		return ""
	}
	lines := []string{"<tools>"}
	if len(functions) > 0 {
		lines = append(lines, "<tool> entries are direct model calls. <available-function-call> entries are async globals inside codemode.")
	}
	for _, tool := range tools {
		lines = append(lines, fmt.Sprintf("<tool name=%q call=%q>", tool.Name, tool.Call))
		if tool.Description != "" {
			lines = append(lines, tool.Description)
		}
		for _, guideline := range tool.Guidelines {
			lines = append(lines, "- "+guideline)
		}
		lines = append(lines, "</tool>")
	}
	for _, function := range functions {
		lines = append(lines, fmt.Sprintf("<available-function-call name=%q call=%q>", function.Name, function.Call))
		if function.Description != "" {
			lines = append(lines, function.Description)
		}
		if function.Example != "" {
			lines = append(lines, "example: "+function.Example)
		}
		lines = append(lines, "</available-function-call>")
		if len(function.Guidelines) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("<function-call-guideline for=%q>", function.Name))
		for _, guideline := range function.Guidelines {
			lines = append(lines, "- "+guideline)
		}
		lines = append(lines, "</function-call-guideline>")
	}
	lines = append(lines, "</tools>")
	return strings.Join(lines, "\n")
}

func renderContext(input *Input) string {
	envLines := environmentLines(&input.Environment)
	if len(envLines) == 0 && len(input.GlobalContext) == 0 && len(input.ProjectContext) == 0 && len(input.Skills) == 0 {
		return ""
	}
	open := "<context>"
	if input.Environment.CWD != "" {
		open = fmt.Sprintf("<context cwd=%q>", input.Environment.CWD)
	}
	lines := []string{open}
	if len(envLines) > 0 {
		lines = append(lines, "<environment>")
		lines = append(lines, envLines...)
		lines = append(lines, "</environment>")
	}
	for _, file := range input.GlobalContext {
		lines = append(lines,
			fmt.Sprintf("<global-context path=%q>", file.Path),
			strings.TrimSpace(file.Body),
			"</global-context>",
		)
	}
	if len(input.ProjectContext) > 0 {
		lines = append(lines, "<project-context>")
		for _, file := range input.ProjectContext {
			lines = append(lines,
				fmt.Sprintf("<file path=%q>", file.Path),
				strings.TrimSpace(file.Body),
				"</file>",
			)
		}
		lines = append(lines, "</project-context>")
	}
	if len(input.Skills) > 0 {
		lines = append(lines,
			"<skills>",
			"Instructions the person keeps for particular kinds of task, one file each. Read a file when your task matches its description.",
		)
		list := append([]skills.Skill(nil), input.Skills...)
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		for _, skill := range list {
			lines = append(lines, fmt.Sprintf("- %s: %s (%s)", skill.Name, skill.Description, skill.Path))
		}
		lines = append(lines, "</skills>")
	}
	lines = append(lines, "</context>")
	return strings.Join(lines, "\n")
}

func environmentLines(env *Environment) []string {
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, label+": "+value)
		}
	}
	add("cwd", env.CWD)
	add("os", env.OS)
	add("shell", env.Shell)
	add("provider", env.Provider)
	add("model", env.Model)
	add("date", env.Date)
	add("git repository", env.GitRoot)
	return lines
}
