package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bluespada/ox/internal/app"
	daemonpkg "github.com/bluespada/ox/internal/network/daemon"
)

// DefaultDebugPprofPort is used when --debug-pprof is passed without a value.
const DefaultDebugPprofPort = 6060

type Options struct {
	Model     string
	Effort    string
	Models    bool
	Prompt    string
	NoSkills  bool
	NoSession bool
	NoTools   bool
	NoDaemon  bool
	ResumeID  string
	// DebugPprof is the loopback port for net/http/pprof; 0 disables it.
	DebugPprof int
}

func (o *Options) NonInteractive() bool { return o.Prompt != "" }

type Command struct {
	Use     string
	Aliases []string
	Short   string
	Long    string
	Version string
	RunE    func(ctx context.Context, cmd *Command, args []string) error

	parent   *Command
	children []*Command
	flags    *FlagSet
	in       io.Reader
	out      io.Writer
	errOut   io.Writer
	args     []string
	argsSet  bool
	help     bool
	version  bool
	// Hidden keeps a command out of help listings; it still parses normally.
	Hidden bool
}

type FlagSet struct {
	fs      *flag.FlagSet
	short   map[string]*flag.Flag
	shortOf map[string]string
}

// ResumeVar requires a session ID or prefix: --resume <id> or --resume=<id>.
func (f *FlagSet) ResumeVar(p *string, name string) {
	f.StringVar(p, name, "", "resume the given session ID or prefix")
}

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

func (f *FlagSet) StringVar(p *string, name, value, usage string) {
	f.StringVarP(p, name, "", value, usage)
}

func (f *FlagSet) StringVarP(p *string, name, short, value, usage string) {
	f.fs.StringVar(p, name, value, usage)
	f.bindShort(short, name)
}

func (f *FlagSet) IntVar(p *int, name string, value int, usage string) {
	f.IntVarP(p, name, "", value, usage)
}

func (f *FlagSet) IntVarP(p *int, name, short string, value int, usage string) {
	f.fs.IntVar(p, name, value, usage)
	f.bindShort(short, name)
}

func (f *FlagSet) BoolVar(p *bool, name string, value bool, usage string) {
	f.BoolVarP(p, name, "", value, usage)
}

func (f *FlagSet) BoolVarP(p *bool, name, short string, value bool, usage string) {
	f.fs.BoolVar(p, name, value, usage)
	f.bindShort(short, name)
}

// portValue is an optional-value flag: bare --name yields bareValue,
// --name=9090 yields 9090.
type portValue struct {
	p         *int
	bareValue int
}

func (v portValue) String() string {
	if v.p == nil {
		return strconv.Itoa(v.bareValue)
	}
	return strconv.Itoa(*v.p)
}

func (v portValue) Set(s string) error {
	if s == "true" {
		*v.p = v.bareValue
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be 1-65535, got %q", s)
	}
	*v.p = n
	return nil
}

func (portValue) IsBoolFlag() bool { return true }

// PortVar registers an optional-value port flag.
// Var registers a custom flag.Value (repeatable flags use this).
func (f *FlagSet) Var(v flag.Value, name, usage string) {
	f.fs.Var(v, name, usage)
}

func (f *FlagSet) PortVar(p *int, name string, bareValue int, usage string) {
	f.fs.Var(portValue{p: p, bareValue: bareValue}, name, usage)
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

func (c *Command) Name() string {
	fields := strings.Fields(c.Use)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (c *Command) Flags() *FlagSet {
	if c.flags == nil {
		c.flags = NewFlagSet(c.Name())
	}
	return c.flags
}

func (c *Command) AddCommand(cmds ...*Command) {
	for _, sub := range cmds {
		sub.parent = c
		c.children = append(c.children, sub)
	}
}

func (c *Command) SetArgs(args []string) {
	c.args = args
	c.argsSet = true
}

func (c *Command) SetIn(r io.Reader) {
	c.in = r
}

func (c *Command) In() io.Reader {
	if r := c.root(); r.in != nil {
		return r.in
	}
	return os.Stdin
}

func (c *Command) SetOut(w io.Writer) {
	c.out = w
}

func (c *Command) SetErr(w io.Writer) {
	c.errOut = w
}

func (c *Command) root() *Command {
	for c.parent != nil {
		c = c.parent
	}
	return c
}

func (c *Command) Out() io.Writer {
	if r := c.root(); r.out != nil {
		return r.out
	}
	return os.Stdout
}

func (c *Command) Err() io.Writer {
	if r := c.root(); r.errOut != nil {
		return r.errOut
	}
	return os.Stderr
}

func (c *Command) findChild(name string) *Command {
	for _, sub := range c.children {
		if sub.Name() == name || slices.Contains(sub.Aliases, name) {
			return sub
		}
	}
	return nil
}

// path is the command's name prefixed by its ancestors: "ox daemon start".
func (c *Command) path() string {
	if c.parent == nil {
		return c.Name()
	}
	return c.parent.path() + " " + c.Name()
}

// usageLine keeps any argument hint written after the first word of Use.
func (c *Command) usageLine() string {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c.Use), c.Name()))
	if rest == "" {
		return c.path()
	}
	return c.path() + " " + rest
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
	fmt.Fprintf(w, "  %s\n", c.usageLine())
	if len(c.children) > 0 {
		fmt.Fprintln(w, "\nCommands:")
		prefix := ""
		if c.parent != nil {
			prefix = c.path()
		}
		c.printCommands(w, prefix)
	}
	fmt.Fprintln(w, "\nFlags:")
	c.Flags().print(w)
}

func (c *Command) printCommands(w io.Writer, prefix string) {
	for _, sub := range c.children {
		if sub.Hidden {
			continue
		}
		name := sub.Name()
		if prefix != "" {
			name = prefix + " " + name
		}
		fmt.Fprintf(w, "  %-12s %s\n", name, sub.Short)
		sub.printCommands(w, name)
	}
}

func (c *Command) Execute() error {
	return c.ExecuteContext(context.Background())
}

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
		if len(cmd.children) > 0 && len(positional) > 0 {
			return fmt.Errorf("unknown command %q for %q", positional[0], cmd.path())
		}
		cmd.printHelp(cmd.Out())
		return nil
	}
	return cmd.RunE(ctx, cmd, positional)
}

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
			a := app.NewApp(&app.Options{NoDaemon: opts.NoDaemon, ResumeID: opts.ResumeID, NoSession: opts.NoSession, Model: opts.Model, Effort: opts.Effort, DebugPprof: opts.DebugPprof, Models: opts.Models})
			defer a.Shutdown()
			return a.Run()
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
	flags.PortVar(&opts.DebugPprof, "debug-pprof", DefaultDebugPprofPort, "serve net/http/pprof on 127.0.0.1:<port> (default 6060)")
	flags.BoolVarP(&opts.NoDaemon, "no-daemon", "d", false, "run in-process without the daemon")
	flags.ResumeVar(&opts.ResumeID, "resume")
	cmd.AddCommand(NewAuthCommand(AuthDeps{}))
	cmd.AddCommand(NewMCPCommand(MCPDeps{}))
	cmd.AddCommand(NewDaemonCommand(func(ctx context.Context, action string, daemon DaemonOptions) error {
		return app.Daemon(ctx, action, &daemonpkg.Options{Mode: daemon.Mode, Port: daemon.Port, Follow: daemon.Follow, LogLevel: daemon.LogLevel, DebugPprof: daemon.DebugPprof, FollowLogs: followDaemonLogs, PrintLogs: printDaemonLogs})
	}))
	return cmd
}
