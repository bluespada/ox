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
			"Use timeoutMs to bound code that may run long. Omit it to use the configured limit. A timeout resets the VM and clears globalThis.",
			"Functions listed under <available-function-call> are async and return promises. Await every call and catch rejected promises to continue after an error.",
			"Batch related work in one call. Invoke several functions, branch, loop, and aggregate results in code.",
			"Return an object from the script. The tool result is {result: <that object>, calls: [<each nested tool call>]}; a script that returns anything else, or nothing, fails.",
			"Return the data the next step needs in the object, not a prose description of it.",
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
