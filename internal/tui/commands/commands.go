// Package commands holds the prompt slash commands and the completion source
// that lists them. A command is dispatched as an event on the actions channel
// over ttrpc; the client catches the event and acts on it, the daemon leaves it
// alone.
package commands

import (
	"strings"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
)

// Command is one prompt slash command. Topic is the actions event the client
// publishes and catches.
type Command struct {
	Name   string
	Detail string
	Topic  protocol.Topic
}

// Invocation is a command found in a submitted prompt and the arguments after
// its name.
type Invocation struct {
	Command Command
	Args    string
}

// All lists the prompt commands in menu order.
var All = []Command{
	{Name: "/quit", Detail: "exit ox", Topic: protocol.TopicClientExit},
	{Name: "/new", Detail: "start a new agent", Topic: protocol.TopicSessionNew},
	{Name: "/resume", Detail: "resume a saved session", Topic: protocol.TopicSessionsPicker},
	{Name: "/reload", Detail: "reload prompts and skills", Topic: protocol.TopicReload},
	{Name: "/model", Detail: "set the session model: <provider>/<model>", Topic: protocol.TopicModelSet},
	{Name: "/effort", Detail: "set the reasoning effort level", Topic: protocol.TopicEffortSet},
	{Name: "/compact", Detail: "compact the context: [focus]", Topic: protocol.TopicCompact},
	{Name: "/mcp", Detail: "manage MCP servers", Topic: protocol.TopicMCPPicker},
}

// Lookup finds the command a submitted prompt names. Arguments after the name
// are kept in Invocation.Args; command names match whole words only.
func Lookup(text string) (Invocation, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return Invocation{}, false
	}
	args := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), fields[0]))
	for _, command := range All {
		if command.Name == fields[0] {
			return Invocation{Command: command, Args: args}, true
		}
	}
	return Invocation{}, false
}

// Source returns the completion source for the slash commands.
func Source() completion.Source {
	items := make([]completion.Item, len(All))
	for i, command := range All {
		items[i] = completion.Item{Value: command.Name, Detail: command.Detail}
	}
	return completion.NewStatic(completion.SigilCommand, items...)
}
