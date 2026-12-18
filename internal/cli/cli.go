// Package cli is a small stdlib-only command framework shaped like cobra.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// Options holds the parsed root flags for ox.
type Options struct {
	Model     string
	Effort    string
	Models    bool
	Prompt    string
	NoSkills  bool
	NoSession bool
	NoTools   bool
}

// NonInteractive reports whether ox runs once on Prompt instead of starting a TUI.
func (o Options) NonInteractive() bool { return o.Prompt != "" }

// Command is one node in a command tree.
type Command struct {
	Use     string
	Short   string
	Long    string
	Version string
	RunE    func(ctx context.Context, cmd *Command, args []string) error

	parent   *Command
	children []*Command
	flags    *FlagSet
	out      io.Writer
	errOut   io.Writer
	args     []string
	argsSet  bool
	help     bool
	version  bool
}

// FlagSet registers flags with typed stdlib helpers and adds short names.
type FlagSet struct {
	fs      *flag.FlagSet
	short   map[string]*flag.Flag
	shortOf map[string]string
}

// NewFlagSet builds an empty flag set whose parse errors go to the caller.
func NewFlagSet(name string) *FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return &FlagSet{fs: fs, short: map[string]*flag.Flag{}, shortOf: map[string]string{}}
}

func (f *FlagSet) bindShort(short, long string) {
	if short == "" {
		return
	}
	if len(short) != 1 {
		panic("cli: short flag must be one byte: " + short)
	}
	fl := f.fs.Lookup(long)
	if fl == nil {
		panic("cli: short flag for unknown long flag: " + long)
	}
	f.short[short] = fl
	f.shortOf[long] = short
}

// StringVar registers a string flag without a short name.
func (f *FlagSet) StringVar(p *string, name, value, usage string) {
	f.StringVarP(p, name, "", value, usage)
}

// StringVarP registers a string flag with a one-letter short name.
func (f *FlagSet) StringVarP(p *string, name, short, value, usage string) {
	f.fs.StringVar(p, name, value, usage)
	f.bindShort(short, name)
}

// BoolVar registers a bool flag without a short name.
func (f *FlagSet) BoolVar(p *bool, name string, value bool, usage string) {
	f.BoolVarP(p, name, "", value, usage)
}

// BoolVarP registers a bool flag with a one-letter short name.
func (f *FlagSet) BoolVarP(p *bool, name, short string, value bool, usage string) {
	f.fs.BoolVar(p, name, value, usage)
	f.bindShort(short, name)
}

func isBool(fl *flag.Flag) bool {
	bf, ok := fl.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

func (f *FlagSet) lookupShort(short string) *flag.Flag {
	if fl, ok := f.short[short]; ok {
		return fl
	}
	for name, fl := range f.short {
		if strings.EqualFold(name, short) {
			return fl
		}
	}
	return nil
}

// parse reads GNU/pacman-style flags: --long, --long=value, --long value,
// -s, -abc (merged bools), -abcvalue (last takes the rest), and --.
func (f *FlagSet) parse(args []string) ([]string, error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			positional = append(positional, args[i+1:]...)
			return positional, nil
		case strings.HasPrefix(arg, "--"):
			name, value, hasValue := strings.Cut(arg[2:], "=")
			fl := f.fs.Lookup(name)
			if fl == nil {
				return nil, fmt.Errorf("unknown flag: --%s", name)
			}
			if isBool(fl) {
				if !hasValue {
					value = "true"
				}
			} else if !hasValue {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("flag --%s needs a value", name)
				}
				i++
				value = args[i]
			}
			if err := fl.Value.Set(value); err != nil {
				return nil, fmt.Errorf("invalid value %q for --%s: %w", value, name, err)
			}
		case strings.HasPrefix(arg, "-") && arg != "-":
			bundle := arg[1:]
			for bundle != "" {
				r, size := utf8.DecodeRuneInString(bundle)
				short := string(r)
				bundle = bundle[size:]
				fl := f.lookupShort(short)
				if fl == nil {
					return nil, fmt.Errorf("unknown flag: -%s", short)
				}
				if isBool(fl) {
					if strings.HasPrefix(bundle, "=") {
						value := bundle[1:]
						bundle = ""
						if err := fl.Value.Set(value); err != nil {
							return nil, fmt.Errorf("invalid value %q for -%s: %w", value, short, err)
						}
						continue
					}
					if err := fl.Value.Set("true"); err != nil {
						return nil, fmt.Errorf("invalid value for -%s: %w", short, err)
					}
					continue
				}
				var value string
				switch {
				case strings.HasPrefix(bundle, "="):
					value = bundle[1:]
					bundle = ""
				case bundle != "":
					value = bundle
					bundle = ""
				default:
					if i+1 >= len(args) {
						return nil, fmt.Errorf("flag -%s needs a value", short)
					}
					i++
					value = args[i]
				}
				if err := fl.Value.Set(value); err != nil {
					return nil, fmt.Errorf("invalid value %q for -%s: %w", value, short, err)
				}
			}
		default:
			positional = append(positional, arg)
		}
	}
	return positional, nil
}

func (f *FlagSet) print(w io.Writer) {
	var list []*flag.Flag
	f.fs.VisitAll(func(fl *flag.Flag) { list = append(list, fl) })
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for _, fl := range list {
		label := "--" + fl.Name
		if s := f.shortOf[fl.Name]; s != "" {
			label = "-" + s + ", " + label
		}
		if !isBool(fl) {
			label += " <value>"
		}
		usage := fl.Usage
		if !isBool(fl) && fl.DefValue != "" {
			usage += " (default " + fl.DefValue + ")"
		}
		fmt.Fprintf(w, "  %-28s %s\n", label, usage)
	}
}

// Name is the command's first word in Use.
func (c *Command) Name() string {
	fields := strings.Fields(c.Use)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// Flags returns the command's flag set.
func (c *Command) Flags() *FlagSet {
	if c.flags == nil {
		c.flags = NewFlagSet(c.Name())
	}
	return c.flags
}

// AddCommand attaches child commands.
func (c *Command) AddCommand(cmds ...*Command) {
	for _, sub := range cmds {
		sub.parent = c
		c.children = append(c.children, sub)
	}
}

// SetArgs overrides the arguments Execute reads instead of os.Args[1:].
func (c *Command) SetArgs(args []string) {
	c.args = args
	c.argsSet = true
}

// SetOut sets the writer the command prints to.
func (c *Command) SetOut(w io.Writer) {
	c.out = w
}

// SetErr sets the writer the command records errors to.
func (c *Command) SetErr(w io.Writer) {
	c.errOut = w
}

func (c *Command) root() *Command {
	for c.parent != nil {
		c = c.parent
	}
	return c
}

// Out returns the configured stdout writer, defaulting to os.Stdout.
func (c *Command) Out() io.Writer {
	if r := c.root(); r.out != nil {
		return r.out
	}
	return os.Stdout
}

// Err returns the configured stderr writer, defaulting to os.Stderr.
func (c *Command) Err() io.Writer {
	if r := c.root(); r.errOut != nil {
		return r.errOut
	}
	return os.Stderr
}

func (c *Command) findChild(name string) *Command {
	for _, sub := range c.children {
		if sub.Name() == name {
			return sub
		}
	}
	return nil
}

func (c *Command) initBuiltins() {
	if c.Flags().fs.Lookup("help") == nil {
		c.Flags().BoolVarP(&c.help, "help", "h", false, "show help")
	}
	if c.Version != "" && c.parent == nil && c.Flags().fs.Lookup("version") == nil {
		c.Flags().BoolVarP(&c.version, "version", "v", false, "print version")
	}
}

func (c *Command) printHelp(w io.Writer) {
	if c.Long != "" {
		fmt.Fprintln(w, c.Long)
	} else if c.Short != "" {
		fmt.Fprintln(w, c.Short)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintf(w, "  %s\n", c.Use)
	if len(c.children) > 0 {
		fmt.Fprintln(w, "\nCommands:")
		for _, sub := range c.children {
			fmt.Fprintf(w, "  %-12s %s\n", sub.Name(), sub.Short)
		}
	}
	fmt.Fprintln(w, "\nFlags:")
	c.Flags().print(w)
}

// Execute parses os.Args[1:] (or SetArgs) and runs the resolved command.
func (c *Command) Execute() error {
	return c.ExecuteContext(context.Background())
}

// ExecuteContext runs the command with ctx.
func (c *Command) ExecuteContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	args := os.Args[1:]
	if c.argsSet {
		args = c.args
	}
	c.initBuiltins()

	cmd := c
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub := cmd.findChild(args[0])
		if sub == nil {
			break
		}
		cmd = sub
		cmd.initBuiltins()
		args = args[1:]
	}

	positional, err := cmd.Flags().parse(args)
	if err != nil {
		return err
	}
	if cmd.help {
		cmd.printHelp(cmd.Out())
		return nil
	}
	if cmd.version {
		fmt.Fprintln(cmd.Out(), cmd.Version)
		return nil
	}
	if cmd.RunE == nil {
		cmd.printHelp(cmd.Out())
		return nil
	}
	return cmd.RunE(ctx, cmd, positional)
}

// New builds the ox root command with the supported flags.
func New(version string, run func(ctx context.Context, cmd *Command, opts Options, args []string) error) *Command {
	var opts Options
	cmd := &Command{
		Use:     "ox [flag] [prompt]",
		Short:   "A minimal, native Go coding agent.",
		Version: version,
		RunE: func(ctx context.Context, c *Command, args []string) error {
			if opts.Prompt == "" && len(args) > 0 {
				opts.Prompt = strings.Join(args, " ")
			}
			if run != nil {
				return run(ctx, c, opts, args)
			}
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&opts.Model, "model", "m", "", "provider-id/model-id")
	flags.StringVarP(&opts.Effort, "effort", "e", "", "effort level")
	flags.BoolVarP(&opts.Models, "models", "M", false, "list available models")
	flags.StringVarP(&opts.Prompt, "prompt", "p", "", "prompt text (non-interactive mode)")
	flags.BoolVarP(&opts.NoSkills, "no-skills", "s", false, "run with no skills")
	flags.BoolVarP(&opts.NoSession, "no-session", "n", false, "run without a session")
	flags.BoolVarP(&opts.NoTools, "no-tools", "t", false, "run with no tools")
	return cmd
}
