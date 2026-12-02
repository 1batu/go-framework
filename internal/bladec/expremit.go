package bladec

import (
	"fmt"
	"strconv"
	"strings"
)

// exprScope is what an expression needs from the view around it.
type exprScope interface {
	// variable returns the pipeline for $name: a template variable when the
	// view declared it, or else a field of the view's data.
	variable(name string, safe bool) (string, error)
	// class returns the exposed name that an @use alias or exposed name
	// stands for.
	class(name string) (string, error)
	// hasFunc reports whether views may call a function named name.
	hasFunc(name string) bool
}

// exprEmitter turns expressions into template pipelines.
type exprEmitter struct {
	scope exprScope
	// safe makes reading a missing field or a nil value's field give nil
	// instead of failing, for ??, isset, empty, and the ternary branches.
	safe bool
}

// compileExpr compiles a PHP expression into a template operand.
func compileExpr(src string, scope exprScope) (string, error) {
	n, err := parseExpr(src)
	if err != nil {
		return "", err
	}

	return (&exprEmitter{scope: scope}).emit(n)
}

func (e *exprEmitter) withSafe(safe bool) *exprEmitter {
	return &exprEmitter{scope: e.scope, safe: safe}
}

func (e *exprEmitter) emitAll(nodes []node) ([]string, error) {
	operands := make([]string, len(nodes))
	for i, n := range nodes {
		operand, err := e.emit(n)
		if err != nil {
			return nil, err
		}
		operands[i] = operand
	}

	return operands, nil
}

func call(fn string, operands ...string) string {
	if len(operands) == 0 {
		return "(" + fn + ")"
	}

	return "(" + fn + " " + strings.Join(operands, " ") + ")"
}

// booleans are the functions whose result is already a bool.
var booleans = []string{"not", "and", "or", "bladeTruthy", "bladeEq", "bladeSame", "bladeLt", "bladeLe", "bladeGt", "bladeGe", "bladeIsset", "bladeEmpty", "bladeIsNull", "bladeIf"}

// truth returns operand as a condition that PHP's rules make true or
// false, where "0" and an empty list are false.
func truth(operand string) string {
	for _, fn := range booleans {
		if strings.HasPrefix(operand, "("+fn+" ") {
			return operand
		}
	}

	return call("bladeTruthy", operand)
}

func quote(s string) string {
	return strconv.Quote(s)
}

func (e *exprEmitter) emit(n node) (string, error) {
	switch n := n.(type) {
	case litNode:
		return n.value, nil
	case varNode:
		return e.scope.variable(n.name, e.safe)
	case interpNode:
		parts, err := e.emitAll(n.parts)
		if err != nil {
			return "", err
		}

		return call("bladeConcat", parts...), nil
	case propNode:
		return e.property(n)
	case methodNode:
		obj, err := e.emit(n.obj)
		if err != nil {
			return "", err
		}
		args, err := e.emitAll(n.args)
		if err != nil {
			return "", err
		}
		fn := "bladeCall"
		if n.nullsafe || e.safe {
			fn = "bladeCallSafe"
		}

		return call(fn, append([]string{obj, quote(exportName(n.name))}, args...)...), nil
	case indexNode:
		obj, err := e.emit(n.obj)
		if err != nil {
			return "", err
		}
		key, err := e.emit(n.key)
		if err != nil {
			return "", err
		}

		return call("bladeIndex", obj, key), nil
	case constNode:
		class, err := e.scope.class(n.class)
		if err != nil {
			return "", err
		}

		return call("bladeStatic", quote(class), quote(n.name)), nil
	case staticNode:
		class, err := e.scope.class(n.class)
		if err != nil {
			return "", err
		}
		args, err := e.emitAll(n.args)
		if err != nil {
			return "", err
		}

		return call("bladeStaticCall", append([]string{quote(class), quote(n.name)}, args...)...), nil
	case funcNode:
		return e.function(n)
	case varCallNode:
		args, err := e.emitAll(n.args)
		if err != nil {
			return "", err
		}
		target, err := e.scope.variable(n.name, false)
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(target, "$") && !strings.HasPrefix(target, "$.") {
			return call("call", append([]string{target}, args...)...), nil
		}
		root, _ := strings.CutSuffix(target, "."+exportName(n.name))

		return call("bladeCall", append([]string{root, quote(exportName(n.name))}, args...)...), nil
	case arrayNode:
		return e.array(n)
	case unaryNode:
		x, err := e.emit(n.x)
		if err != nil {
			return "", err
		}
		if n.op == "!" {
			return call("not", truth(x)), nil
		}

		return call("bladeNeg", x), nil
	case binaryNode:
		return e.binary(n)
	case ternaryNode:
		cond, err := e.emit(n.cond)
		if err != nil {
			return "", err
		}
		els, err := e.withSafe(true).emit(n.els)
		if err != nil {
			return "", err
		}
		if n.then == nil {
			return call("bladeElvis", cond, els), nil
		}
		then, err := e.withSafe(true).emit(n.then)
		if err != nil {
			return "", err
		}

		return call("bladeTernary", cond, then, els), nil
	case castNode:
		x, err := e.emit(n.x)
		if err != nil {
			return "", err
		}

		return call("bladeCast", quote(n.to), x), nil
	case assignNode:
		return "", fmt.Errorf("assignments are only allowed in @php")
	}

	return "", fmt.Errorf("unsupported expression")
}

func (e *exprEmitter) property(n propNode) (string, error) {
	obj, err := e.emit(n.obj)
	if err != nil {
		return "", err
	}
	name := exportName(n.name)
	if n.nullsafe || e.safe {
		return call("bladeGet", obj, quote(name)), nil
	}
	if strings.HasPrefix(obj, "$") || strings.HasPrefix(obj, "(") {
		return obj + "." + name, nil
	}

	return "", fmt.Errorf("can't read ->%s of a literal", n.name)
}

func (e *exprEmitter) binary(n binaryNode) (string, error) {
	right := e
	if n.op == "??" {
		right = e.withSafe(true)
	}
	left := e
	if n.op == "??" {
		left = e.withSafe(true)
	}
	l, err := left.emit(n.l)
	if err != nil {
		return "", err
	}
	r, err := right.emit(n.r)
	if err != nil {
		return "", err
	}
	switch n.op {
	case "&&", "and":
		return call("and", truth(l), truth(r)), nil
	case "||", "or":
		return call("or", truth(l), truth(r)), nil
	case "==":
		return call("bladeEq", l, r), nil
	case "!=", "<>":
		return call("not", call("bladeEq", l, r)), nil
	case "===":
		return call("bladeSame", l, r), nil
	case "!==":
		return call("not", call("bladeSame", l, r)), nil
	case "??":
		return call("bladeCoalesce", l, r), nil
	case ".":
		return concat(l, r), nil
	}
	fn, ok := map[string]string{
		"<": "bladeLt", "<=": "bladeLe", ">": "bladeGt", ">=": "bladeGe", "<=>": "bladeCmp",
		"+": "bladeAdd", "-": "bladeSub", "*": "bladeMul", "/": "bladeDiv", "%": "bladeMod", "**": "bladePow",
	}[n.op]
	if !ok {
		return "", fmt.Errorf("the %q operator isn't supported in Blade expressions", n.op)
	}

	return call(fn, l, r), nil
}

// concat joins two operands with bladeConcat, flattening a chain of dots
// into one call.
func concat(l, r string) string {
	if strings.HasPrefix(l, "(bladeConcat ") {
		return strings.TrimSuffix(l, ")") + " " + r + ")"
	}

	return call("bladeConcat", l, r)
}

func (e *exprEmitter) array(n arrayNode) (string, error) {
	positional := true
	for _, item := range n.items {
		if item.key != nil {
			positional = false
		}
	}
	if positional {
		values := make([]string, len(n.items))
		for i, item := range n.items {
			value, err := e.emit(item.value)
			if err != nil {
				return "", err
			}
			values[i] = value
		}

		return call("list", values...), nil
	}

	var pairs []string
	next := 0
	for _, item := range n.items {
		var key string
		if item.key == nil {
			key = strconv.Itoa(next)
			next++
		} else {
			var err error
			if key, err = e.emit(item.key); err != nil {
				return "", err
			}
			if i, err := strconv.Atoi(key); err == nil && i >= next {
				next = i + 1
			}
		}
		value, err := e.emit(item.value)
		if err != nil {
			return "", err
		}
		pairs = append(pairs, key, value)
	}

	return call("bladeArray", pairs...), nil
}

// phpFuncs are PHP and Laravel functions, and the helper that a view
// calls in their place.
var phpFuncs = map[string]string{
	"count":         "bladeCount",
	"is_null":       "bladeIsNull",
	"strtoupper":    "upper",
	"strtolower":    "lower",
	"ucwords":       "title",
	"ucfirst":       "bladeUcfirst",
	"lcfirst":       "bladeLcfirst",
	"trim":          "bladeTrim",
	"strlen":        "bladeStrlen",
	"mb_strlen":     "bladeStrlen",
	"implode":       "bladeImplode",
	"explode":       "bladeExplode",
	"json_encode":   "bladeJSON",
	"in_array":      "bladeInArray",
	"array_keys":    "bladeKeys",
	"array_values":  "bladeValues",
	"nl2br":         "bladeNl2br",
	"e":             "bladeEscape",
	"str_repeat":    "bladeRepeat",
	"str_contains":  "bladeContains",
	"str_replace":   "bladeReplace",
	"sprintf":       "printf",
	"number_format": "bladeNumberFormat",
	"config":        "bladeConfig",
	"asset":         "url",
	"csrf_token":    "csrfToken",
	"csrf_field":    "csrfField",
	"method_field":  "methodField",
	"auth":          "bladeAuth",
	"request":       "bladeRequest",
	"old":           "old",
	"session":       "session",
	"url":           "url",
	"now":           "now",
	"dump":          "dump",
	"vite":          "vite",
}

func (e *exprEmitter) function(n funcNode) (string, error) {
	name := n.name
	switch strings.ToLower(name) {
	case "isset", "empty":
		args, err := e.withSafe(true).emitAll(n.args)
		if err != nil {
			return "", err
		}
		if strings.ToLower(name) == "isset" {
			return call("bladeIsset", args...), nil
		}
		if len(args) != 1 {
			return "", fmt.Errorf("empty takes one value")
		}

		return call("bladeEmpty", args[0]), nil
	case "route":
		return e.route(n.args)
	case "auth":
		if len(n.args) > 0 {
			return "", fmt.Errorf("auth() doesn't take a guard in Blade for Go")
		}

		return call("bladeAuth", "(user)"), nil
	case "__", "trans", "trans_choice":
		return "", fmt.Errorf("%s isn't supported: Laravel for Go has no translations yet", name)
	}

	args, err := e.emitAll(n.args)
	if err != nil {
		return "", err
	}
	if fn, ok := phpFuncs[name]; ok {
		return call(fn, args...), nil
	}
	if e.scope.hasFunc(name) {
		return call(name, args...), nil
	}

	return "", fmt.Errorf("unknown function %s: add it to ViewFuncs, or expose it with blade.Expose", name)
}

// route compiles route('name', ['param' => $value]) into the route
// helper's name and parameter pairs.
func (e *exprEmitter) route(args []node) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("route takes a route's name")
	}
	operands, err := e.emitAll(args[:1])
	if err != nil {
		return "", err
	}
	for _, arg := range args[1:] {
		array, ok := arg.(arrayNode)
		if !ok {
			operand, err := e.emit(arg)
			if err != nil {
				return "", err
			}
			operands = append(operands, operand)
			continue
		}
		for _, item := range array.items {
			if item.key != nil {
				key, err := e.emit(item.key)
				if err != nil {
					return "", err
				}
				operands = append(operands, key)
			}
			value, err := e.emit(item.value)
			if err != nil {
				return "", err
			}
			operands = append(operands, value)
		}
	}

	return call("route", operands...), nil
}
