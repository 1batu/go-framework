package bladec

import (
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/internal/bladeval"
)

// The nodes of a PHP expression that a Blade view writes.
type (
	node interface{}

	varNode    struct{ name string }
	litNode    struct{ value string }
	interpNode struct{ parts []node }
	propNode   struct {
		obj      node
		name     string
		nullsafe bool
	}
	methodNode struct {
		obj      node
		name     string
		args     []node
		nullsafe bool
	}
	indexNode struct{ obj, key node }
	constNode struct{ class, name string }
	// staticNode is a call such as Format::money($x).
	staticNode struct {
		class, name string
		args        []node
	}
	funcNode struct {
		name string
		args []node
	}
	// varCallNode is a call of a variable, such as $isError().
	varCallNode struct {
		name string
		args []node
	}
	arrayNode struct{ items []arrayItem }
	arrayItem struct{ key, value node }
	unaryNode struct {
		op string
		x  node
	}
	binaryNode struct {
		op   string
		l, r node
	}
	ternaryNode struct{ cond, then, els node }
	castNode    struct {
		to string
		x  node
	}
	assignNode struct {
		target string
		op     string
		value  node
	}
)

type exprToken struct {
	kind  byte // v variable, i identifier, n number, s string, d double-quoted string, o operator
	text  string
	start int
}

// lexExpr splits a PHP expression into tokens.
func lexExpr(src string) ([]exprToken, error) {
	var tokens []exprToken
	ops := []string{"===", "!==", "<=>", "**=", "...", "?->", "??=", "->", "=>", "::", "==", "!=", "<>", "<=", ">=", "&&", "||", "??", "++", "--", "+=", "-=", "*=", "/=", ".=", "%=", "**",
		"+", "-", "*", "/", "%", ".", "<", ">", "!", "?", ":", "(", ")", "[", "]", ",", "=", ";", "{", "}", "@", "&", "|"}
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '$' && i+1 < len(src) && isIdentStart(src[i+1]):
			j := i + 1
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			tokens = append(tokens, exprToken{'v', src[i+1 : j], i})
			i = j
		case isIdentStart(c) || c == '\\':
			j := i
			for j < len(src) && (isIdentPart(src[j]) || src[j] == '\\') {
				j++
			}
			tokens = append(tokens, exprToken{'i', src[i:j], i})
			i = j
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.' || src[j] == '_') {
				if src[j] == '.' && (j+1 >= len(src) || src[j+1] < '0' || src[j+1] > '9') {
					break
				}
				j++
			}
			tokens = append(tokens, exprToken{'n', strings.ReplaceAll(src[i:j], "_", ""), i})
			i = j
		case c == '\'' || c == '"':
			text, end, err := scanString(src, i)
			if err != nil {
				return nil, err
			}
			kind := byte('s')
			if c == '"' {
				kind = 'd'
			}
			tokens = append(tokens, exprToken{kind, text, i})
			i = end
		default:
			matched := false
			for _, op := range ops {
				if strings.HasPrefix(src[i:], op) {
					tokens = append(tokens, exprToken{'o', op, i})
					i += len(op)
					matched = true
					break
				}
			}
			if !matched {
				return nil, fmt.Errorf("unexpected %q", string(c))
			}
		}
	}

	return tokens, nil
}

// scanString returns the contents of the quoted string at src[start],
// unescaped as PHP does, and the index after its closing quote.
func scanString(src string, start int) (string, int, error) {
	quote := src[start]
	var b strings.Builder
	for i := start + 1; i < len(src); i++ {
		c := src[i]
		if c == quote {
			return b.String(), i + 1, nil
		}
		if c != '\\' || i+1 >= len(src) {
			b.WriteByte(c)
			continue
		}
		next := src[i+1]
		switch {
		case next == quote || next == '\\':
			b.WriteByte(next)
			i++
		case quote == '"' && next == 'n':
			b.WriteByte('\n')
			i++
		case quote == '"' && next == 't':
			b.WriteByte('\t')
			i++
		case quote == '"' && next == '$':
			// Kept escaped, so interpolation leaves it as a literal dollar.
			b.WriteString(`\$`)
			i++
		default:
			b.WriteByte(c)
		}
	}

	return "", 0, fmt.Errorf("unterminated string")
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

// exprParser parses the tokens of a PHP expression.
type exprParser struct {
	tokens []exprToken
	pos    int
	src    string
}

// parseExpr parses src as one PHP expression.
func parseExpr(src string) (node, error) {
	p, err := newExprParser(src)
	if err != nil {
		return nil, err
	}
	n, err := p.expr(0)
	if err != nil {
		return nil, err
	}
	if !p.done() {
		return nil, p.unexpected()
	}

	return n, nil
}

// parseArgs parses src as a comma-separated list of PHP expressions, as a
// directive's arguments are.
func parseArgs(src string) ([]node, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	p, err := newExprParser(src)
	if err != nil {
		return nil, err
	}
	var args []node
	for {
		n, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		args = append(args, n)
		if p.done() {
			return args, nil
		}
		if !p.accept(",") {
			return nil, p.unexpected()
		}
		if p.done() {
			return args, nil
		}
	}
}

// parseStatements parses the statements of a @php block: assignments and
// expressions, separated by semicolons.
func parseStatements(src string) ([]node, error) {
	p, err := newExprParser(src)
	if err != nil {
		return nil, err
	}
	var statements []node
	for !p.done() {
		if p.accept(";") {
			continue
		}
		n, err := p.statement()
		if err != nil {
			return nil, err
		}
		statements = append(statements, n)
		if !p.done() && !p.accept(";") {
			return nil, p.unexpected()
		}
	}

	return statements, nil
}

func newExprParser(src string) (*exprParser, error) {
	tokens, err := lexExpr(src)
	if err != nil {
		return nil, err
	}

	return &exprParser{tokens: tokens, src: src}, nil
}

func (p *exprParser) done() bool {
	return p.pos >= len(p.tokens)
}

func (p *exprParser) peek() exprToken {
	if p.done() {
		return exprToken{}
	}

	return p.tokens[p.pos]
}

func (p *exprParser) isOp(op string) bool {
	t := p.peek()

	return t.kind == 'o' && t.text == op
}

func (p *exprParser) accept(op string) bool {
	if p.isOp(op) {
		p.pos++

		return true
	}

	return false
}

func (p *exprParser) expect(op string) error {
	if !p.accept(op) {
		if p.done() {
			return fmt.Errorf("expected %q at the end", op)
		}

		return fmt.Errorf("expected %q, not %q", op, p.peek().text)
	}

	return nil
}

func (p *exprParser) unexpected() error {
	if p.done() {
		return fmt.Errorf("unexpected end")
	}

	return fmt.Errorf("unexpected %q", p.peek().text)
}

func (p *exprParser) statement() (node, error) {
	t := p.peek()
	if t.kind == 'v' && p.pos+1 < len(p.tokens) {
		next := p.tokens[p.pos+1]
		if next.kind == 'o' {
			switch next.text {
			case "=", "+=", "-=", "*=", "/=", ".=", "%=", "??=":
				p.pos += 2
				value, err := p.expr(0)
				if err != nil {
					return nil, err
				}

				return assignNode{target: t.text, op: next.text, value: value}, nil
			case "++", "--":
				p.pos += 2

				return assignNode{target: t.text, op: next.text}, nil
			}
		}
	}

	return p.expr(0)
}

// Binding powers of the binary operators, from loosest to tightest, as in
// PHP. The ternary operator binds looser than all of them.
var binaryPower = map[string]int{
	"??": 15,
	"||": 20, "or": 20,
	"&&": 30, "and": 30,
	"==": 40, "!=": 40, "===": 40, "!==": 40, "<>": 40, "<=>": 40,
	"<": 45, "<=": 45, ">": 45, ">=": 45,
	".": 50,
	"+": 55, "-": 55,
	"*": 60, "/": 60, "%": 60,
	"**": 75,
}

const ternaryPower = 10

func (p *exprParser) binaryOp() (string, int) {
	t := p.peek()
	op := t.text
	if t.kind == 'i' {
		op = strings.ToLower(op)
		if op != "and" && op != "or" {
			return "", 0
		}
	} else if t.kind != 'o' {
		return "", 0
	}

	return op, binaryPower[op]
}

func (p *exprParser) expr(minPower int) (node, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		if p.isOp("?") && minPower < ternaryPower {
			p.pos++
			if p.accept(":") {
				els, err := p.expr(ternaryPower)
				if err != nil {
					return nil, err
				}
				left = ternaryNode{cond: left, els: els}
				continue
			}
			then, err := p.expr(ternaryPower)
			if err != nil {
				return nil, err
			}
			if err := p.expect(":"); err != nil {
				return nil, err
			}
			els, err := p.expr(ternaryPower)
			if err != nil {
				return nil, err
			}
			left = ternaryNode{cond: left, then: then, els: els}
			continue
		}
		op, power := p.binaryOp()
		if power == 0 || power <= minPower {
			return left, nil
		}
		p.pos++
		next := power
		if op == "??" || op == "**" {
			next = power - 1 // right-associative
		}
		right, err := p.expr(next)
		if err != nil {
			return nil, err
		}
		left = binaryNode{op: op, l: left, r: right}
	}
}

func (p *exprParser) unary() (node, error) {
	t := p.peek()
	if t.kind == 'o' {
		switch t.text {
		case "!", "-", "+":
			p.pos++
			x, err := p.expr(70)
			if err != nil {
				return nil, err
			}
			if t.text == "+" {
				return x, nil
			}

			return unaryNode{op: t.text, x: x}, nil
		case "@":
			p.pos++

			return p.unary()
		case "(":
			if to, ok := p.cast(); ok {
				x, err := p.expr(70)
				if err != nil {
					return nil, err
				}

				return castNode{to: to, x: x}, nil
			}
		case "&", "|", "...":
			return nil, fmt.Errorf("%q isn't supported in Blade expressions", t.text)
		}
	}
	if t.kind == 'i' && strings.EqualFold(t.text, "not") {
		return nil, fmt.Errorf("use ! instead of not")
	}

	return p.postfix()
}

// cast parses a cast such as (int), when the tokens start with one.
func (p *exprParser) cast() (string, bool) {
	if p.pos+2 >= len(p.tokens) {
		return "", false
	}
	name, closing := p.tokens[p.pos+1], p.tokens[p.pos+2]
	if name.kind != 'i' || closing.kind != 'o' || closing.text != ")" {
		return "", false
	}
	switch to := strings.ToLower(name.text); to {
	case "int", "integer", "float", "double", "string", "bool", "boolean", "array":
		p.pos += 3

		return to, true
	}

	return "", false
}

func (p *exprParser) postfix() (node, error) {
	n, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		switch {
		case p.isOp("->") || p.isOp("?->"):
			nullsafe := p.peek().text == "?->"
			p.pos++
			name := p.peek()
			if name.kind != 'i' {
				return nil, fmt.Errorf("expected a property or method name after ->")
			}
			p.pos++
			if p.isOp("(") {
				args, err := p.callArgs()
				if err != nil {
					return nil, err
				}
				n = methodNode{obj: n, name: name.text, args: args, nullsafe: nullsafe}
				continue
			}
			n = propNode{obj: n, name: name.text, nullsafe: nullsafe}
		case p.isOp("["):
			p.pos++
			if p.isOp("]") {
				return nil, fmt.Errorf("appending with [] isn't supported in Blade expressions")
			}
			key, err := p.expr(0)
			if err != nil {
				return nil, err
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
			n = indexNode{obj: n, key: key}
		case p.isOp("("):
			v, ok := n.(varNode)
			if !ok {
				return nil, fmt.Errorf("only functions, methods, and variables can be called")
			}
			args, err := p.callArgs()
			if err != nil {
				return nil, err
			}
			n = varCallNode{name: v.name, args: args}
		default:
			return n, nil
		}
	}
}

func (p *exprParser) callArgs() ([]node, error) {
	if err := p.expect("("); err != nil {
		return nil, err
	}
	var args []node
	for !p.accept(")") {
		if p.done() {
			return nil, fmt.Errorf("expected \")\" at the end")
		}
		if p.peek().kind == 'i' && p.pos+1 < len(p.tokens) && p.tokens[p.pos+1].text == ":" && p.tokens[p.pos+1].kind == 'o' {
			return nil, fmt.Errorf("named arguments aren't supported in Blade expressions")
		}
		arg, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
		if !p.accept(",") {
			if err := p.expect(")"); err != nil {
				return nil, err
			}
			break
		}
	}

	return args, nil
}

func (p *exprParser) primary() (node, error) {
	if p.done() {
		return nil, fmt.Errorf("expected a value at the end")
	}
	t := p.peek()
	p.pos++
	switch t.kind {
	case 'v':
		return varNode{name: t.text}, nil
	case 'n':
		return litNode{value: t.text}, nil
	case 's':
		return litNode{value: strconv.Quote(t.text)}, nil
	case 'd':
		return interpolate(t.text)
	case 'i':
		return p.identifier(t)
	}
	switch t.text {
	case "(":
		n, err := p.expr(0)
		if err != nil {
			return nil, err
		}

		return n, p.expect(")")
	case "[":
		return p.array("]")
	}

	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *exprParser) identifier(t exprToken) (node, error) {
	name := strings.TrimPrefix(t.text, "\\")
	switch lower := strings.ToLower(name); lower {
	case "true", "false":
		return litNode{value: lower}, nil
	case "null":
		return litNode{value: "nil"}, nil
	case "new", "fn", "function", "match", "static", "self", "parent", "clone", "include", "require", "throw", "yield", "print", "echo", "list", "instanceof":
		return nil, fmt.Errorf("%q isn't supported in Blade for Go: move the logic to Go code and pass the result to the view", name)
	case "array":
		if p.isOp("(") {
			p.pos++

			return p.array(")")
		}
	}
	if p.accept("::") {
		member := p.peek()
		if member.kind != 'i' {
			return nil, fmt.Errorf("%s:: needs a member name, as in %s::Name", name, name)
		}
		p.pos++
		if p.isOp("(") {
			args, err := p.callArgs()
			if err != nil {
				return nil, err
			}

			return staticNode{class: name, name: member.text, args: args}, nil
		}

		return constNode{class: name, name: member.text}, nil
	}
	if p.isOp("(") {
		args, err := p.callArgs()
		if err != nil {
			return nil, err
		}

		return funcNode{name: name, args: args}, nil
	}

	return nil, fmt.Errorf("unknown constant %q: Blade for Go has no global constants, so pass the value to the view", name)
}

func (p *exprParser) array(closing string) (node, error) {
	var items []arrayItem
	for !p.accept(closing) {
		if p.done() {
			return nil, fmt.Errorf("expected %q at the end", closing)
		}
		if p.isOp("...") {
			return nil, fmt.Errorf("spreading arrays with ... isn't supported in Blade expressions")
		}
		value, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		item := arrayItem{value: value}
		if p.accept("=>") {
			item.key = value
			if item.value, err = p.expr(0); err != nil {
				return nil, err
			}
		}
		items = append(items, item)
		if !p.accept(",") {
			if err := p.expect(closing); err != nil {
				return nil, err
			}
			break
		}
	}

	return arrayNode{items: items}, nil
}

// interpolate parses a double-quoted PHP string's $variables and {$...}
// expressions.
func interpolate(text string) (node, error) {
	var parts []node
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			parts = append(parts, litNode{value: strconv.Quote(literal.String())})
			literal.Reset()
		}
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\\' && i+1 < len(text) && text[i+1] == '$':
			literal.WriteByte('$')
			i++
		case c == '{' && i+1 < len(text) && text[i+1] == '$':
			end := matchingBrace(text, i)
			if end < 0 {
				return nil, fmt.Errorf("unclosed { in string")
			}
			n, err := parseExpr(text[i+1 : end])
			if err != nil {
				return nil, err
			}
			flush()
			parts = append(parts, n)
			i = end
		case c == '$' && i+1 < len(text) && isIdentStart(text[i+1]):
			j := i + 1
			for j < len(text) && isIdentPart(text[j]) {
				j++
			}
			var n node = varNode{name: text[i+1 : j]}
			if strings.HasPrefix(text[j:], "->") && j+2 < len(text) && isIdentStart(text[j+2]) {
				k := j + 2
				for k < len(text) && isIdentPart(text[k]) {
					k++
				}
				n = propNode{obj: n, name: text[j+2 : k]}
				j = k
			}
			flush()
			parts = append(parts, n)
			i = j - 1
		default:
			literal.WriteByte(c)
		}
	}
	flush()
	if len(parts) == 0 {
		return litNode{value: `""`}, nil
	}
	if len(parts) == 1 {
		if lit, ok := parts[0].(litNode); ok {
			return lit, nil
		}
	}

	return interpNode{parts: parts}, nil
}

func matchingBrace(text string, open int) int {
	depth := 0
	for i := open; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}

	return -1
}

// exportName returns the exported Go name for a PHP name.
func exportName(name string) string {
	return bladeval.ExportName(name)
}

func splitWords(name string) []string {
	return bladeval.SplitWords(name)
}
