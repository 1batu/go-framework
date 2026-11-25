package laravel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/str"
)

// factoriesDir is where make:factory writes factories, and modelsDir is
// where it finds their models, relative to the application's base path.
const (
	factoriesDir = "database/factories"
	modelsDir    = "models"
)

type makeFactoryCommand struct{ app *App }

func (*makeFactoryCommand) Name() string        { return "make:factory" }
func (*makeFactoryCommand) Description() string { return "Create a model factory" }

func (*makeFactoryCommand) Arguments() []Argument {
	return []Argument{{Name: "MODEL", Description: "The model's type, such as Post", Required: true}}
}

func (m *makeFactoryCommand) Run(_ context.Context, c *console.Console) error {
	return m.app.makeFactory(c, c.Args[0])
}

// makeFactory writes a factory for the model called name to the factories
// directory, with a fake value for each of the model's columns that it
// knows how to fill.
func (a *App) makeFactory(c *console.Console, name string) error {
	name = strings.TrimSpace(name)
	if !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`).MatchString(name) {
		return fmt.Errorf("model name `%s` needs to start with a letter and have only letters and digits", name)
	}
	name = str.UpperFirst(name)
	file := str.Snake(name)
	if strings.HasSuffix(file, "_test") {
		return fmt.Errorf("model name `%s` can't end in `Test`, since Go builds a file whose name ends in `_test.go` only for tests", name)
	}

	base := a.Config().App.BasePath
	module, err := modulePath(base)
	if err != nil {
		return err
	}
	files, err := parseModels(filepath.Join(base, modelsDir))
	if err != nil {
		return err
	}
	model, ok := findType(files, name).(*ast.StructType)
	if !ok {
		return fmt.Errorf("the `%s` package has no `%s` model; create the model first", modelsDir, name)
	}

	dir := filepath.Join(base, factoriesDir)
	existing, err := factoryNames(dir)
	if err != nil {
		return err
	}
	var parents, missing []factoryParent
	for _, parent := range requiredParents(files, model) {
		if i := slices.IndexFunc(parent.models, func(m string) bool { return existing[m] }); i >= 0 {
			parent.models = parent.models[i : i+1]
			parents = append(parents, parent)
		} else {
			missing = append(missing, parent)
		}
	}

	display := filepath.ToSlash(filepath.Join(factoriesDir, file+".go"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(dir, file+".go"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("a factory already exists in `%s`", display)
	}
	if err != nil {
		return err
	}
	_, err = out.Write(factoryStub(module, name, factoryFields(model, firstConstants(files)), parents))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}

	c.Success("Factory created at `" + display + "`.")
	noun := strings.ReplaceAll(str.Snake(name), "_", " ")
	for _, parent := range missing {
		switch len(parent.models) {
		case 0:
			c.Warnf("No model implements `%s` yet, so the factory doesn't create %s `%s` for each %s.",
				parent.iface, article(parent.relation), parent.relation, noun)
		case 1:
			c.Warnf("There's no `%[2]s` factory yet, so the factory doesn't create %[4]s `%[1]s` for each %[3]s. Run `make:factory %[2]s`, then add `.For(%[1]q, %[2]s)` to the factory.",
				parent.relation, parent.models[0], noun, article(parent.relation))
		default:
			c.Warnf("There's no `%[2]s` factory yet, so the factory doesn't create %[4]s `%[1]s` for each %[3]s. Run `make:factory` for one of them, then add `.For(%[1]q, %[5]s)` to the factory.",
				parent.relation, strings.Join(parent.models, "` or `"), noun, article(parent.relation), parent.models[0])
		}
	}

	return nil
}

// modulePath returns the module path that the go.mod in dir declares, such
// as app.
func modulePath(dir string) (string, error) {
	file, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("the application's `go.mod` can't be read: %w", err)
	}
	defer file.Close()

	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if path, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "module "); ok {
			return strings.Trim(strings.TrimSpace(path), `"`), nil
		}
	}

	return "", errors.New("the application's `go.mod` declares no module")
}

// A factoryField is a column that a new factory fills, with the Go
// expression of its fake value.
type factoryField struct {
	name, value string
}

// parseModels parses the files of the models package in dir.
func parseModels(dir string) ([]*ast.File, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("`%s` can't be read: %w", filepath.ToSlash(filepath.Join(modelsDir, filepath.Base(path))), err)
		}
		files = append(files, parsed)
	}

	return files, nil
}

// findType returns the type that a declaration in files called name
// declares, such as a model's struct, or nil.
func findType(files []*ast.File, name string) ast.Expr {
	for _, file := range files {
		for _, decl := range file.Decls {
			decl, ok := decl.(*ast.GenDecl)
			if !ok || decl.Tok != token.TYPE {
				continue
			}
			for _, spec := range decl.Specs {
				if spec := spec.(*ast.TypeSpec); spec.Name.Name == name {
					return spec.Type
				}
			}
		}
	}

	return nil
}

// factoryFields returns the columns of model that a factory fills: each
// exported column but the key, the timestamps, foreign keys, a morph_to
// relationship's type column, and columns that may be NULL or have a
// default, with a fake value for its name and type. A field of a type that
// the models package declares constants of, such as a status, gets the first
// constant. Other fields are left for the developer.
func factoryFields(model *ast.StructType, constants map[string]string) []factoryField {
	morphTypes := map[string]bool{}
	for _, field := range model.Fields.List {
		if field.Tag == nil {
			continue
		}
		kind, _, _ := strings.Cut(reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("model"), ",")
		for _, name := range field.Names {
			morphTypes[name.Name+"Type"] = kind == "morph_to"
		}
	}

	var fields []factoryField
	for _, field := range model.Fields.List {
		var tag reflect.StructTag
		if field.Tag != nil {
			tag = reflect.StructTag(strings.Trim(field.Tag.Value, "`"))
		}
		column, options, _ := strings.Cut(tag.Get("db"), ",")
		if _, relationship := tag.Lookup("model"); relationship || column == "-" || strings.Contains(options, "default") {
			continue
		}
		for _, name := range field.Names {
			foreignKey := strings.HasSuffix(name.Name, "ID") && name.Name != "UUID" && name.Name != "ULID"
			if !name.IsExported() || foreignKey || morphTypes[name.Name] || name.Name == "CreatedAt" || name.Name == "UpdatedAt" {
				continue
			}
			typ := types.ExprString(field.Type)
			value := fakeValue(name.Name, typ)
			if constant, ok := constants[typ]; ok {
				value = "models." + constant
			}
			if value != "" {
				fields = append(fields, factoryField{name.Name, value})
			}
		}
	}

	return fields
}

// firstConstants returns, for each type that files declare constants of, the
// name of its first exported constant in source order, such as Draft for a
// PostStatus.
func firstConstants(files []*ast.File) map[string]string {
	first := map[string]string{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				typ, ok := value.Type.(*ast.Ident)
				if !ok {
					continue
				}
				if _, seen := first[typ.Name]; seen {
					continue
				}
				if i := slices.IndexFunc(value.Names, (*ast.Ident).IsExported); i >= 0 {
					first[typ.Name] = value.Names[i].Name
				}
			}
		}
	}

	return first
}

// fakeValue returns the Go expression of a fake value for a field, or ""
// for a type that a factory doesn't fill.
func fakeValue(name, typ string) string {
	column := db.ColumnName(name)
	switch typ {
	case "string":
		return fakeText(column)
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		if typ == "int" {
			return "fake.Number(1, 100)"
		}

		return typ + "(fake.Number(1, 100))"
	case "float64":
		return "fake.Float(1, 100)"
	case "float32":
		return "float32(fake.Float(1, 100))"
	case "numeric.Decimal":
		return "fake.Decimal(1, 999, 2)"
	case "bool":
		return "fake.Boolean(50)"
	case "time.Time":
		return "fake.Past(365 * 24 * time.Hour)"
	}

	return ""
}

// fakeText returns the Go expression of fake text for a string column.
func fakeText(column string) string {
	switch {
	case column == "email" || strings.HasSuffix(column, "_email"):
		return "fake.Unique().Email()"
	case column == "password":
		return "fake.Password()"
	case column == "name":
		return "fake.Name()"
	case column == "first_name", column == "last_name", column == "company", column == "city", column == "state", column == "country", column == "country_code", column == "postal_code":
		return "fake." + str.Studly(column) + "()"
	case column == "zip" || column == "zip_code" || column == "postcode":
		return "fake.PostalCode()"
	case column == "username" || column == "user_name":
		return "fake.Unique().UserName()"
	case column == "slug":
		return "fake.Unique().Slug()"
	case column == "uuid":
		return "fake.UUID()"
	case column == "ulid":
		return "fake.ULID()"
	case column == "ip" || column == "ip_address" || column == "ipv4":
		return "fake.IPv4()"
	case column == "ipv6":
		return "fake.IPv6()"
	case column == "title" || column == "subject" || column == "headline":
		return "fake.Sentence()"
	case column == "body" || column == "content" || column == "description" || column == "bio" || column == "summary":
		return "fake.Paragraph()"
	case strings.Contains(column, "phone"):
		return "fake.PhoneNumber()"
	case strings.Contains(column, "address"):
		return "fake.StreetAddress()"
	case column == "url" || column == "website" || strings.HasSuffix(column, "_url"):
		return "fake.URL()"
	}

	return "fake.Word()"
}

// A factoryParent is a belongs_to or morph_to relationship whose key can't
// be NULL, so each model a factory creates needs a parent from a factory of
// one of models. A belongs_to relationship has one model, and a morph_to
// relationship has each model that implements its interface, iface.
type factoryParent struct {
	relation, iface string
	models          []string
}

// requiredParents returns the belongs_to and morph_to relationships of
// model, one of the models in files, whose key field isn't a pointer.
func requiredParents(files []*ast.File, model *ast.StructType) []factoryParent {
	columns := map[string]ast.Expr{}
	for _, field := range model.Fields.List {
		column := ""
		if field.Tag != nil {
			column, _, _ = strings.Cut(reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("db"), ",")
		}
		for _, name := range field.Names {
			if column == "" || len(field.Names) > 1 {
				columns[db.ColumnName(name.Name)] = field.Type
			} else {
				columns[column] = field.Type
			}
		}
	}

	var parents []factoryParent
	for _, field := range model.Fields.List {
		if field.Tag == nil {
			continue
		}
		kind, options, _ := strings.Cut(reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("model"), ",")
		if kind != "belongs_to" && kind != "morph_to" {
			continue
		}
		related := strings.TrimPrefix(types.ExprString(field.Type), "*")
		for _, name := range field.Names {
			relation := str.Snake(name.Name)
			key := relation + "_id"
			for option := range strings.SplitSeq(options, ",") {
				if foreignKey, ok := strings.CutPrefix(option, "foreign_key="); ok && kind == "belongs_to" {
					key = foreignKey
				}
			}
			if typ, ok := columns[key]; !ok {
				continue
			} else if _, nullable := typ.(*ast.StarExpr); nullable {
				continue
			}
			if kind == "belongs_to" {
				parents = append(parents, factoryParent{relation: relation, models: []string{related}})
			} else {
				parents = append(parents, factoryParent{relation: relation, iface: related, models: implementers(files, related)})
			}
		}
	}

	return parents
}

// implementers returns the names of the structs in files that have each
// method of the interface called iface, in alphabetical order.
func implementers(files []*ast.File, iface string) []string {
	typ, ok := findType(files, iface).(*ast.InterfaceType)
	if !ok {
		return nil
	}
	var required []string
	for _, method := range typ.Methods.List {
		for _, name := range method.Names {
			required = append(required, name.Name)
		}
	}
	if len(required) == 0 {
		return nil
	}

	methods := map[string]map[string]bool{}
	var structs []string
	for _, file := range files {
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil {
					continue
				}
				receiver := decl.Recv.List[0].Type
				if star, ok := receiver.(*ast.StarExpr); ok {
					receiver = star.X
				}
				if ident, ok := receiver.(*ast.Ident); ok {
					if methods[ident.Name] == nil {
						methods[ident.Name] = map[string]bool{}
					}
					methods[ident.Name][decl.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok {
						if _, ok := spec.Type.(*ast.StructType); ok {
							structs = append(structs, spec.Name.Name)
						}
					}
				}
			}
		}
	}

	var names []string
	for _, name := range structs {
		if !slices.ContainsFunc(required, func(method string) bool { return !methods[name][method] }) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	return names
}

// factoryNames returns the names of the package-level variables in the
// factories in dir, such as User.
func factoryNames(dir string) (map[string]bool, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("`%s` can't be read: %w", filepath.ToSlash(filepath.Join(factoriesDir, filepath.Base(path))), err)
		}
		for _, decl := range parsed.Decls {
			if decl, ok := decl.(*ast.GenDecl); ok && decl.Tok == token.VAR {
				for _, spec := range decl.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						names[name.Name] = true
					}
				}
			}
		}
	}

	return names, nil
}

// factoryStub returns a new factory's source.
func factoryStub(module, name string, fields []factoryField, parents []factoryParent) []byte {
	var values strings.Builder
	usesTime := false
	for _, field := range fields {
		fmt.Fprintf(&values, "\t\t%s: %s,\n", field.name, field.value)
		usesTime = usesTime || strings.Contains(field.value, "time.")
	}
	var chain strings.Builder
	for _, parent := range parents {
		fmt.Fprintf(&chain, ".For(%q, %s)", parent.relation, parent.models[0])
	}
	imports := `"github.com/laravel/go-framework/factory"`
	if usesTime {
		imports = `"time"` + "\n\n" + imports
	}

	source := fmt.Sprintf(`package factories

import (
	%s

	%q
)

// %[3]s makes %[4]s %[7]s with fake values.
var %[3]s = factory.New(func(fake *factory.Faker) models.%[3]s {
	return models.%[3]s{
%[5]s	}
})%[6]s
`, imports, module+"/"+modelsDir, name, article(name), values.String(), chain.String(), strings.ReplaceAll(str.Snake(name), "_", " "))

	formatted, err := format.Source([]byte(source))
	if err != nil {
		panic("laravel: the factory stub doesn't parse: " + err.Error())
	}

	return formatted
}

// article returns "a" or "an" for a noun, as in "an incident".
func article(noun string) string {
	if strings.ContainsRune("aeioAEIO", rune(noun[0])) {
		return "an"
	}

	return "a"
}
