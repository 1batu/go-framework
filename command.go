package laravel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/web"
)

const usage = `Usage: <application> [command] [options]

Commands:
  serve          Start the HTTP server. This is the default.
  route:list     List registered routes.
  key:generate   Set the application key.

Run a command with --help to see its options.
`

// Run builds the application that options describe and runs the command
// the command line names, as [App.Run] does. It is all that main needs:
//
//	func main() {
//		laravel.Run(bootstrap.Options())
//	}
//
// When the application can't be built or the command fails, Run prints the
// error to standard error and exits with status 1.
func Run(options Options) {
	app, err := New(options)
	if err == nil {
		err = app.Run(context.Background())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Run runs the command the command line names and returns when it is done.
// With no command it serves the application until ctx is done or the
// process is told to stop.
//
// Run makes the application's logger the default one and sets the .env
// file's variables in the process's environment, so call it from main,
// before the program starts other goroutines.
func (a *App) Run(ctx context.Context) error {
	slog.SetDefault(a.logger)

	if a.env != nil {
		if err := a.env.Export(); err != nil {
			return err
		}
	}

	return a.run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

func (a *App) run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	name := "serve"
	switch {
	case len(args) == 0:
	case args[0] == "-h" || args[0] == "-help" || args[0] == "--help":
		name = "help"
	case !strings.HasPrefix(args[0], "-"):
		name, args = args[0], args[1:]
	}

	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)

	var command func() error
	switch name {
	case "serve":
		server := a.Config().Server
		host := flags.String("host", server.Host, "the address to listen on")
		port := flags.Int("port", server.Port, "the port to listen on")
		command = func() error {
			return a.serve(ctx, net.JoinHostPort(*host, strconv.Itoa(*port)), stderr)
		}
	case "route:list":
		var filter routeFilter
		asJSON := flags.Bool("json", false, "print the routes as JSON")
		flags.StringVar(&filter.path, "path", "", "only list routes whose path contains this text")
		flags.StringVar(&filter.method, "method", "", "only list routes that answer this method")
		flags.StringVar(&filter.name, "name", "", "only list routes whose name contains this text")
		command = func() error { return a.listRoutes(stdout, stderr, filter, *asJSON) }
	case "key:generate":
		show := flags.Bool("show", false, "print the key instead of writing it to .env")
		force := flags.Bool("force", false, "replace the key the application already has")
		command = func() error { return a.generateKey(stdout, stderr, *show, *force) }
	case "help", "list":
		_, err := io.WriteString(stdout, usage)

		return err
	default:
		return fmt.Errorf("unknown command `%s`: run `help` to list the commands", name)
	}

	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return err
	case flags.NArg() > 0:
		return fmt.Errorf("unexpected argument `%s`", flags.Arg(0))
	}

	return command()
}

// routeFilter is what route:list's options keep. Empty fields keep every
// route.
type routeFilter struct {
	path, method, name string
}

func (f routeFilter) keeps(route web.Route) bool {
	answers := len(route.Methods) == 0 || slices.ContainsFunc(route.Methods, func(method string) bool {
		return strings.EqualFold(method, f.method)
	})

	return strings.Contains(route.URI, f.path) && strings.Contains(route.Name, f.name) && (f.method == "" || answers)
}

func (a *App) listRoutes(stdout, stderr io.Writer, filter routeFilter, asJSON bool) error {
	type row struct {
		Domain  string   `json:"domain"`
		Methods []string `json:"methods"`
		URI     string   `json:"uri"`
		Name    string   `json:"name"`
		Handler string   `json:"handler"`
	}

	routes := a.Routes()
	if health := a.kernel.Health; health != "" {
		routes = append(routes, web.Route{URI: health, Methods: []string{http.MethodGet, http.MethodHead}, Handler: "health check"})
	}

	rows := []row{}
	for _, route := range routes {
		if filter.keeps(route) {
			rows = append(rows, row{route.Domain, route.Methods, route.URI, route.Name, route.Handler})
		}
	}

	if asJSON {
		if err := json.MarshalWrite(stdout, rows); err != nil {
			return err
		}
		_, err := io.WriteString(stdout, "\n")

		return err
	}

	if len(rows) == 0 {
		_, err := fmt.Fprintln(stderr, "No routes found.")

		return err
	}

	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Method\tURI\tName\tHandler")
	for _, row := range rows {
		methods := "ANY"
		if len(row.Methods) > 0 {
			methods = strings.Join(row.Methods, "|")
		}

		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", methods, row.Domain+row.URI, row.Name, row.Handler)
	}

	return table.Flush()
}

// keyLine matches the line of a .env file that sets APP_KEY.
var keyLine = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?APP_KEY[ \t]*=.*$`)

func (a *App) generateKey(stdout, stderr io.Writer, show, force bool) error {
	app := a.Config().App
	key := crypt.GenerateKey(app.Cipher)

	if show {
		_, err := fmt.Fprintln(stdout, key)

		return err
	}

	if app.Key != "" && !force {
		return errors.New("the application already has a key: pass `--force` to replace it, which signs out every visitor and makes encrypted data unreadable unless the old key is in `APP_PREVIOUS_KEYS`")
	}

	path := filepath.Join(app.BasePath, ".env")
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		contents, err = os.ReadFile(filepath.Join(app.BasePath, ".env.example"))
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

	_, err = fmt.Fprintln(stderr, "Application key set.")

	return err
}
