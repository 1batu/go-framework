package laravel

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/internal/console"
	"github.com/laravel/go-framework/web"
)

// Run builds the application that options describe and runs the command
// the command line names, as [App.Run] does. It is all that main needs:
//
//	func main() {
//		laravel.Run(bootstrap.Options())
//	}
//
// When the application can't be built or the command fails, Run prints the
// error to standard error and exits with status 1, or with status 2 when the
// command line is wrong. A command that stops because the process was told
// to stop exits with status 130 and prints nothing.
func Run(options Options) {
	app, err := New(options)
	if err == nil {
		err = app.Run(context.Background())
	}
	if err == nil {
		return
	}

	switch {
	case errors.Is(err, errInterrupted):
		os.Exit(130)
	case errors.Is(err, errCancelled):
		os.Exit(1)
	}
	console.New(os.Stdout, os.Stderr).Error(err.Error())
	if errors.As(err, new(usageError)) {
		os.Exit(2)
	}
	os.Exit(1)
}

// Run runs the command the command line names and returns when it is done.
// With no command it serves the application until ctx is done or the
// process is told to stop.
//
// The command's context ends when the process gets SIGINT or SIGTERM, such
// as when someone presses Ctrl+C, so the command may finish the work in
// hand and return. A second signal ends the process at once.
//
// Run makes the application's logger the default one and sets the .env
// file's variables in the process's environment, so call it from main,
// before the program starts other goroutines.
func (a *App) Run(ctx context.Context) error {
	slog.SetDefault(a.kernel.Logger)

	if err := config.ReadEnv(a.root).Export(); err != nil {
		return err
	}

	out := console.New(os.Stdout, os.Stderr)
	out.Input = console.TerminalInput(os.Stdin)

	return a.run(ctx, filepath.Base(os.Args[0]), os.Args[1:], out)
}

func (a *App) run(ctx context.Context, program string, args []string, out *console.Output) error {
	signalled, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Once the first signal ends the context, a second ends the process.
	context.AfterFunc(signalled, stop)

	err := a.runCommand(signalled, program, args, out)
	if errors.Is(err, context.Canceled) && signalled.Err() != nil && ctx.Err() == nil {
		return errInterrupted
	}

	return err
}

// errInterrupted is a command that stopped because the process was told to
// stop. It exits with status 130 and prints nothing more.
var errInterrupted = errors.New("laravel: the command was interrupted")

func (a *App) runCommand(ctx context.Context, program string, args []string, out *console.Output) error {
	name := "serve"
	switch {
	case len(args) == 0:
	case isHelp(args[0]):
		name, args = "help", args[1:]
	case !strings.HasPrefix(args[0], "-"):
		name, args = args[0], args[1:]
	}

	commands := a.commands(ctx, program, out)
	command := find(commands, name)
	if command == nil {
		return unknownCommand(program, name)
	}
	if command.raw {
		if len(args) > 0 && isHelp(args[0]) {
			return out.Line(command.help(program, out.Stdout))
		}

		return command.run(args)
	}

	rest, help, err := command.parse(program, args)
	switch {
	case err != nil:
		return err
	case help:
		return out.Line(command.help(program, out.Stdout))
	}

	return command.run(rest)
}

// commands returns Laravel's commands and the application's own, with their
// options bound to the values that run reads.
func (a *App) commands(ctx context.Context, program string, out *console.Output) []*command {
	server := a.Config().Server
	host, port := server.Host, server.Port
	var filter routeFilter
	var asJSON, withMiddleware, show, force, seed bool
	var create, table, database string

	var commands []*command
	commands = []*command{
		{
			name:         "help",
			description:  "Display help for a command",
			argument:     "COMMAND",
			argumentHelp: "The command to describe; omit it to list all commands",
			run: func(args []string) error {
				if len(args) == 0 {
					return out.Line(listing(program, commands, out.Stdout))
				}

				command := find(commands, args[0])
				if command == nil {
					return unknownCommand(program, args[0])
				}

				return out.Line(command.help(program, out.Stdout))
			},
		},
		{
			name:        "list",
			description: "List the available commands",
			run:         func([]string) error { return out.Line(listing(program, commands, out.Stdout)) },
		},
		{
			name:        "serve",
			description: "Serve the application",
			options: []option{
				stringOption("host", "ADDRESS", "The address to listen on, instead of the server configuration's", &host),
				{name: "port", value: "PORT", help: "The port to listen on, instead of the server configuration's", set: func(value string) error {
					number, err := strconv.Atoi(value)
					switch {
					case err != nil && !errors.Is(err, strconv.ErrRange):
						return errors.New("expected a whole number")
					case err != nil || number < 0 || number > 65535:
						return errors.New("expected a number from 0 to 65535")
					}
					port = number

					return nil
				}},
			},
			run: func([]string) error {
				return a.serve(ctx, net.JoinHostPort(host, strconv.Itoa(port)), out)
			},
		},
		{
			name:        "route:list",
			description: "List registered routes",
			options: []option{
				boolOption("json", "Print the routes as JSON", &asJSON),
				stringOption("path", "TEXT", "Only include URIs containing this text", &filter.path),
				stringOption("name", "TEXT", "Only include names containing this text", &filter.name),
				stringOption("handler", "TEXT", "Only include handlers containing this text", &filter.handler),
				stringOption("method", "METHOD", "Only include routes that answer this method", &filter.method),
				boolOption("middleware", "Show each route's middleware under its handler", &withMiddleware),
			},
			run: func([]string) error { return a.listRoutes(out, filter, asJSON, withMiddleware) },
		},
		{
			name:        "key:generate",
			description: "Generate an application key",
			options: []option{
				boolOption("show", "Print the key without changing `.env`", &show),
				boolOption("force", "Replace an existing key, making previously encrypted data unreadable", &force),
			},
			run: func([]string) error { return a.generateKey(out, show, force) },
		},
		{
			name:        "cache:clear",
			description: "Clear the application cache",
			run:         func([]string) error { return a.clearCache(ctx, out) },
		},
		{
			name:        "migrate",
			description: "Run the database migrations",
			options: []option{
				boolOption("force", "Run without asking in production, and create a missing database", &force),
				stringOption("database", "NAME", "The connection to migrate, instead of the default database", &database),
				boolOption("seed", "Run the seeders after migrating", &seed),
			},
			run: func([]string) error { return a.migrate(ctx, out, database, force, false, seed) },
		},
		{
			name:        "migrate:fresh",
			description: "Drop all tables and run every migration",
			options: []option{
				boolOption("force", "Run without asking in production, and create a missing database", &force),
				stringOption("database", "NAME", "The connection to migrate, instead of the default database", &database),
				boolOption("seed", "Run the seeders after migrating", &seed),
			},
			run: func([]string) error { return a.migrate(ctx, out, database, force, true, seed) },
		},
		{
			name:        "migrate:status",
			description: "Show whether each migration has run",
			options:     []option{stringOption("database", "NAME", "The connection to read, instead of the default database", &database)},
			run:         func([]string) error { return a.migrationStatus(ctx, out, database) },
		},
		{
			name:         "db:seed",
			description:  "Seed the database with rows",
			argument:     "SEEDER",
			argumentHelp: "The seeder to run; omit it to run every seeder",
			options: []option{
				boolOption("force", "Run without asking in production", &force),
				stringOption("database", "NAME", "The connection to seed, instead of the default database", &database),
			},
			run: func(args []string) error {
				name := ""
				if len(args) > 0 {
					name = args[0]
				}

				return a.seed(ctx, out, database, name, force)
			},
		},
		{
			name:         "make:migration",
			description:  "Create a migration",
			argument:     "NAME",
			argumentHelp: "The migration's name: create_posts_table creates posts, and add_slug_to_posts_table changes it",
			required:     true,
			options: []option{
				stringOption("create", "TABLE", "The table the migration creates", &create),
				stringOption("table", "TABLE", "The table the migration changes", &table),
			},
			run: func(args []string) error { return a.makeMigration(out, args[0], create, table) },
		},
	}

	// help and list read commands when they run, so they see these too.
	commands = append(commands, a.own(ctx)...)

	return commands
}

// A Command is a command of the application's own, which it runs by name,
// as it runs migrate. Add one with [Options.Commands]:
//
//	laravel.Command{
//		Name:        "posts:prune",
//		Description: "Delete drafts that nobody has edited in a month",
//		Run: func(ctx context.Context, app *laravel.App, args []string) error {
//			_, err := app.DB().Exec(ctx, "delete from posts where published_at is null and updated_at < ?", time.Now().AddDate(0, -1, 0))
//
//			return err
//		},
//	}
type Command struct {
	// Name is the name the command line uses, such as posts:prune. A
	// colon groups the command with others of the same prefix in list.
	Name string
	// Description is the command's line in list and the first line of its
	// help.
	Description string
	// Run runs the command with the arguments after its name. Parse
	// options with a flag.FlagSet of your own. The context ends when the
	// process gets SIGINT or SIGTERM. An error is printed and exits with
	// status 1, except one that wraps the context's error after a signal,
	// which exits with status 130 and prints nothing.
	Run func(ctx context.Context, app *App, args []string) error
}

// own returns the application's own commands, with their arguments passed
// to Run as they are.
func (a *App) own(ctx context.Context) []*command {
	commands := make([]*command, 0, len(a.ownCommands))
	for _, own := range a.ownCommands {
		commands = append(commands, &command{
			name:         own.Name,
			description:  own.Description,
			argument:     "ARGS",
			argumentHelp: "The command's arguments and options",
			raw:          true,
			run:          func(args []string) error { return own.Run(ctx, a, args) },
		})
	}

	return commands
}

// checkCommands returns the commands of the packages and the application,
// with the application's in place of a package's of the same name. The
// error names each command that can't be added.
func checkCommands(packages, application []Command, builtIn []*command) ([]Command, error) {
	var commands []Command
	var errs []error
	add := func(from string, c Command, replace bool) {
		switch at := slices.IndexFunc(commands, func(other Command) bool { return other.Name == c.Name }); {
		case c.Name == "" || strings.ContainsAny(c.Name, " \t") || strings.HasPrefix(c.Name, "-"):
			errs = append(errs, fmt.Errorf("laravel: %s has a command named %q: give it a name without spaces, such as posts:prune", from, c.Name))
		case c.Run == nil:
			errs = append(errs, fmt.Errorf("laravel: the command %s from %s has no Run function", c.Name, from))
		case find(builtIn, c.Name) != nil:
			errs = append(errs, fmt.Errorf("laravel: %s has a command named %s, which is one of Laravel's: give it another name", from, c.Name))
		case at >= 0 && replace:
			commands[at] = c
		case at >= 0:
			errs = append(errs, fmt.Errorf("laravel: %s has a command named %s, which another command already has", from, c.Name))
		default:
			commands = append(commands, c)
		}
	}

	for _, c := range packages {
		add("a package", c, false)
	}
	fromPackages := len(commands)
	for i, c := range application {
		// The application's commands replace a package's, but not each
		// other.
		replace := slices.IndexFunc(commands[:fromPackages], func(other Command) bool { return other.Name == c.Name }) >= 0 &&
			!slices.ContainsFunc(application[:i], func(other Command) bool { return other.Name == c.Name })
		add("Options.Commands", c, replace)
	}

	return commands, errors.Join(errs...)
}

// A command is one of the application's commands.
type command struct {
	name, description string
	// argument names the command's argument, such as COMMAND, and
	// argumentHelp explains it. Most commands take none.
	argument, argumentHelp string
	// required makes the argument one the command can't run without.
	required bool
	// raw passes every argument to run as it is, for the application's own
	// commands, which parse their options themselves.
	raw     bool
	options []option
	// run runs the command with the arguments that aren't options.
	run func(args []string) error
}

// An option is one of a command's options, such as --port.
type option struct {
	name string
	// value names the option's value, such as PORT. A switch, such as
	// --json, has none.
	value string
	help  string
	set   func(value string) error
}

func boolOption(name, help string, to *bool) option {
	return option{name: name, help: help, set: func(string) error {
		*to = true

		return nil
	}}
}

func stringOption(name, value, help string, to *string) option {
	return option{name: name, value: value, help: help, set: func(value string) error {
		*to = value

		return nil
	}}
}

func find(commands []*command, name string) *command {
	for _, command := range commands {
		if command.name == name {
			return command
		}
	}

	return nil
}

// A usageError is a mistake on the command line, for which Run exits with
// status 2.
type usageError struct {
	message string
	// usage is the usage line shown below the message. Empty shows none.
	usage string
}

func (e usageError) Error() string {
	text := e.message
	if e.usage != "" {
		text += "\n\nUsage: " + e.usage
	}

	return text + "\n\nFor more information, try `--help`."
}

func unknownCommand(program, name string) error {
	return usageError{fmt.Sprintf("unknown command `%s`", name), program + " [OPTIONS] <COMMAND>"}
}

// parse sets the options in args and returns the arguments that aren't
// options. help reports whether args ask for the command's help.
func (c *command) parse(program string, args []string) (rest []string, help bool, err error) {
	unexpected := func(format string, values ...any) error {
		return usageError{fmt.Sprintf(format, values...), c.usage(program, console.Plain)}
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if isHelp(arg) {
			return nil, true, nil
		}
		if !strings.HasPrefix(arg, "-") {
			rest = append(rest, arg)
			continue
		}

		// Options take one dash or two, as Go's flag package accepts them.
		name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		at := slices.IndexFunc(c.options, func(option option) bool { return option.name == name })
		if at < 0 {
			given, _, _ := strings.Cut(arg, "=")

			return nil, false, unexpected("unexpected argument `%s`", given)
		}
		option := c.options[at]

		switch {
		case option.value == "" && hasValue:
			return nil, false, unexpected("unexpected value `%s` for `--%s`; no more values were expected", value, name)
		case option.value != "" && !hasValue:
			if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, false, usageError{message: fmt.Sprintf("argument `--%s` requires a value", name)}
			}
			i++
			value = args[i]
		}

		if err := option.set(value); err != nil {
			return nil, false, usageError{message: fmt.Sprintf("invalid value `%s` for `--%s`\n%s", value, name, err)}
		}
	}

	if len(rest) > 0 && c.argument == "" {
		return nil, false, unexpected("unexpected argument `%s`", rest[0])
	}
	if len(rest) > 1 {
		return nil, false, unexpected("unexpected argument `%s`", rest[1])
	}
	if len(rest) == 0 && c.required {
		return nil, false, unexpected("missing required argument `<%s>`", c.argument)
	}

	return rest, false, nil
}

// isHelp reports whether arg asks for help: -h, -help, or --help.
func isHelp(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help"
}

// usage returns the command's usage line, such as app route:list [OPTIONS].
func (c *command) usage(program string, colors console.Colors) string {
	usage := console.Accent.Paint(program+" "+c.name, colors) + " " + console.Muted.Paint("[OPTIONS]", colors)
	if c.argument != "" {
		usage += " " + console.Muted.Paint(c.argumentName(), colors)
	}

	return usage
}

// argumentName returns the argument as usage shows it: <NAME> when it is
// required, and [NAME] when it isn't.
func (c *command) argumentName() string {
	if c.required {
		return "<" + c.argument + ">"
	}

	return "[" + c.argument + "]"
}

// help returns the command's help: its description, usage, argument, and
// options, each option's help on a line below it.
func (c *command) help(program string, colors console.Colors) string {
	heading := func(text string) string { return console.Bold(text, colors) }
	accent := func(text string) string { return console.Accent.Paint(text, colors) }

	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s %s\n\n", c.description, heading("Usage:"), c.usage(program, colors))

	if c.argument != "" {
		fmt.Fprintf(&b, "%s\n  %s\n          %s\n\n", heading("Arguments:"), console.Muted.Paint(c.argumentName(), colors), c.argumentHelp)
	}

	b.WriteString(heading("Options:") + "\n")
	for _, option := range c.options {
		name := "      " + accent("--"+option.name)
		if option.value != "" {
			name += " " + console.Muted.Paint("<"+option.value+">", colors)
		}
		fmt.Fprintf(&b, "%s\n          %s\n\n", name, option.help)
	}
	fmt.Fprintf(&b, "  %s, %s\n          Print help", accent("-h"), accent("--help"))

	return b.String()
}

// listing returns the commands' listing, which help and list show: the
// commands without a namespace first, then each namespace's commands
// under its name, in alphabetical order.
func listing(program string, commands []*command, colors console.Colors) string {
	namespace := func(command *command) string {
		namespace, _, found := strings.Cut(command.name, ":")
		if !found {
			return ""
		}

		return namespace
	}

	sorted := slices.Clone(commands)
	slices.SortFunc(sorted, func(a, b *command) int {
		return cmp.Or(cmp.Compare(namespace(a), namespace(b)), cmp.Compare(a.name, b.name))
	})

	width := len("-h, --help")
	for _, command := range commands {
		width = max(width, len(command.name))
	}

	heading := func(text string) string { return console.Bold(text, colors) }
	accent := func(text string) string { return console.Accent.Paint(text, colors) }
	muted := func(text string) string { return console.Muted.Paint(text, colors) }

	var b strings.Builder
	fmt.Fprintf(&b, "Laravel for Go\n\n%s %s %s %s\n\n", heading("Usage:"), accent(program), muted("[OPTIONS]"), muted("<COMMAND>"))
	fmt.Fprintf(&b, "%s\n  %s, %s%s  Print help\n\n", heading("Options:"), accent("-h"), accent("--help"), strings.Repeat(" ", width-len("-h, --help")))
	b.WriteString(heading("Commands:"))

	previous := ""
	for _, command := range sorted {
		if group := namespace(command); group != previous {
			b.WriteString("\n\n" + heading(" "+group))
			previous = group
		}
		fmt.Fprintf(&b, "\n  %s  %s", accent(fmt.Sprintf("%-*s", width, command.name)), command.description)
	}

	return b.String()
}

// routeFilter is what route:list's options keep. Empty fields keep every
// route.
type routeFilter struct {
	path, method, name, handler string
}

func (f routeFilter) keeps(route web.Route) bool {
	answers := len(route.Methods) == 0 || slices.ContainsFunc(route.Methods, func(method string) bool {
		return strings.EqualFold(method, f.method)
	})

	return strings.Contains(route.URI, f.path) && strings.Contains(route.Name, f.name) &&
		strings.Contains(route.Handler, f.handler) && (f.method == "" || answers)
}

func (a *App) listRoutes(out *console.Output, filter routeFilter, asJSON, withMiddleware bool) error {
	type row struct {
		Domain     string   `json:"domain"`
		Methods    []string `json:"methods"`
		URI        string   `json:"uri"`
		Name       string   `json:"name"`
		Handler    string   `json:"handler"`
		Middleware []string `json:"middleware"`
	}

	// The health check answers before routing, so it comes first.
	routes := a.Routes()
	if health := a.kernel.Health; health != "" {
		routes = slices.Insert(routes, 0, web.Route{URI: health, Methods: []string{http.MethodGet, http.MethodHead}, Handler: "health check"})
	}

	rows := []row{}
	for _, route := range routes {
		if filter.keeps(route) {
			rows = append(rows, row{route.Domain, route.Methods, route.URI, route.Name, route.Handler, route.Middleware})
		}
	}

	if asJSON {
		encoded, err := json.Marshal(rows)
		if err != nil {
			return err
		}

		return out.Line(string(encoded))
	}

	if len(rows) == 0 {
		out.Info("No routes found.")

		return nil
	}

	domains := slices.ContainsFunc(rows, func(row row) bool { return row.Domain != "" })
	names := slices.ContainsFunc(rows, func(row row) bool { return row.Name != "" })
	handlers := make([]string, len(rows))
	var middleware []string
	for i, row := range rows {
		handlers[i] = row.Handler
		middleware = append(middleware, row.Middleware...)
	}

	columns := []console.Column{{Header: "Method", Tone: console.Accent}}
	if domains {
		columns = append(columns, console.Column{Header: "Domain", Tone: console.Default})
	}
	columns = append(columns, console.Column{Header: "URI", Tone: console.Default})
	if names {
		columns = append(columns, console.Column{Header: "Name", Tone: console.Default})
	}
	columns = append(columns, console.Column{Header: "Handler", Tone: console.Default})

	var cells [][]string
	for _, row := range rows {
		methods := "ANY"
		if len(row.Methods) > 0 {
			methods = strings.Join(row.Methods, "|")
		}

		cell := []string{methods}
		if domains {
			cell = append(cell, row.Domain)
		}
		cell = append(cell, row.URI)
		if names {
			cell = append(cell, row.Name)
		}
		cells = append(cells, append(cell, handlerLabel(row.Handler, handlers)))

		// Each middleware gets a line of its own under the handler.
		if withMiddleware {
			for _, name := range row.Middleware {
				line := make([]string, len(columns))
				line[len(line)-1] = "⇂ " + handlerLabel(name, middleware)
				cells = append(cells, line)
			}
		}
	}

	return out.Listing(columns, cells)
}

// closure matches the name Go gives a function literal, such as
// app/routes.Web.func1.
var closure = regexp.MustCompile(`\.func\d+(\.\d+)*$`)

// handlerLabel returns a handler's name as route:list shows it: its
// package's last path element and the function, such as welcome.Show, with
// as many more elements as it takes to tell it from the other handlers.
// Function literals are Closure, and descriptions such as "view welcome"
// stay as they are.
func handlerLabel(handler string, handlers []string) string {
	if strings.Contains(handler, " ") {
		return handler
	}
	if closure.MatchString(handler) {
		return "Closure"
	}

	last := func(name string, elements int) string {
		parts := strings.Split(name, "/")

		return strings.Join(parts[max(len(parts)-elements, 0):], "/")
	}
	for elements := 1; elements < strings.Count(handler, "/")+1; elements++ {
		label := last(handler, elements)
		if !slices.ContainsFunc(handlers, func(other string) bool { return other != handler && last(other, elements) == label }) {
			return label
		}
	}

	return handler
}

// keyLine matches the line of a .env file that sets APP_KEY.
var keyLine = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?APP_KEY[ \t]*=.*$`)

func (a *App) generateKey(out *console.Output, show, force bool) error {
	app := a.Config().App
	key := crypt.GenerateKey(app.Cipher)

	if show {
		return out.Line(key)
	}

	if app.Key != "" && !force {
		return errors.New("the application already has a key: pass `--force` to replace it, which signs out every visitor and makes encrypted data unreadable unless the old key is in `APP_PREVIOUS_KEYS`")
	}

	path := filepath.Join(a.root, ".env")
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		contents, err = os.ReadFile(filepath.Join(a.root, ".env.example"))
		if errors.Is(err, fs.ErrNotExist) {
			contents, err = nil, nil
		}
	}
	if err != nil {
		return err
	}

	line := "APP_KEY=" + key
	updated := string(contents)
	if keyLine.MatchString(updated) {
		updated = keyLine.ReplaceAllLiteralString(updated, line)
	} else {
		if updated != "" && !strings.HasSuffix(updated, "\n") {
			updated += "\n"
		}
		updated += line + "\n"
	}

	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		return err
	}

	out.Success("Application key set.")

	return nil
}

func (a *App) clearCache(ctx context.Context, out *console.Output) error {
	if err := a.Cache().Flush(ctx); err != nil {
		return err
	}

	if _, ok := a.Cache().Store().(*cache.MemoryStore); ok {
		out.Warn("The `memory` cache store only reaches this process, so other processes keep their entries.")
	}
	out.Success("Cache cleared.")

	return nil
}
