// Package numeric holds [Decimal], an exact decimal number for prices,
// balances, and other amounts that a float64 would round:
//
//	price, err := numeric.Parse("19.99")
//	total := price.Mul(numeric.FromInt(3)) // 59.97
//
// A Decimal reads and writes NUMERIC and DECIMAL columns, decodes from form
// fields and JSON, and encodes to JSON as a string, so a client keeps every
// digit.
package numeric

import (
	"bytes"
	"database/sql/driver"
	"encoding/json/v2"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// maxExponent is the largest exponent that [Parse] reads, so input such as
// 1e999999999 can't make a number of a billion digits.
const maxExponent = 1000

// A Decimal is an exact decimal number with a fixed number of digits after
// its point, its scale: 19.990 has a scale of 3. The zero value is 0.
//
// A Decimal is immutable, so its methods return a new Decimal, and a copy is
// safe to share. Compare Decimals with [Decimal.Cmp] or [Decimal.Equal],
// not ==, since 1.5 and 1.50 are equal numbers with different scales.
type Decimal struct {
	// unscaled is the number times 10 to the power of scale. Nil is zero.
	unscaled *big.Int
	scale    int32
}

var ten = big.NewInt(10)

// Parse reads a decimal such as "19.99", "-0.5", or "1.5e3". It keeps the
// digits as written, so "19.90" has a scale of 2.
func Parse(s string) (Decimal, error) {
	text := s
	exponent := 0
	if i := strings.IndexAny(text, "eE"); i >= 0 {
		e, err := strconv.Atoi(text[i+1:])
		if err != nil || e > maxExponent || e < -maxExponent {
			return Decimal{}, syntaxError(s)
		}
		text, exponent = text[:i], e
	}

	sign := ""
	if text != "" && (text[0] == '-' || text[0] == '+') {
		sign, text = text[:1], text[1:]
	}
	whole, fraction, _ := strings.Cut(text, ".")
	digits := whole + fraction
	if digits == "" || strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return Decimal{}, syntaxError(s)
	}

	unscaled, _ := new(big.Int).SetString(sign+digits, 10)
	scale := len(fraction) - exponent
	if scale < 0 {
		unscaled.Mul(unscaled, pow10(-scale))
		scale = 0
	}

	return Decimal{unscaled, int32(scale)}, nil
}

func syntaxError(s string) error {
	return fmt.Errorf("numeric: %q isn't a decimal number, such as 19.99", s)
}

// MustParse is [Parse] for a decimal your code writes, such as a constant.
// It panics when s isn't a decimal.
func MustParse(s string) Decimal {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}

	return d
}

// FromInt returns n as a Decimal with no digits after the point.
func FromInt(n int64) Decimal {
	return Decimal{big.NewInt(n), 0}
}

// New returns unscaled divided by 10 to the power of scale, so New(1999, 2)
// is 19.99, for an amount kept in cents. A negative scale counts as 0.
func New(unscaled int64, scale int32) Decimal {
	return Decimal{big.NewInt(unscaled), max(scale, 0)}
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(ten, big.NewInt(int64(n)), nil)
}

func (d Decimal) int() *big.Int {
	if d.unscaled == nil {
		return new(big.Int)
	}

	return d.unscaled
}

// rescaled returns d's unscaled value at a scale at least d's own.
func (d Decimal) rescaled(scale int32) *big.Int {
	if scale == d.scale {
		return d.int()
	}

	return new(big.Int).Mul(d.int(), pow10(int(scale-d.scale)))
}

// Scale returns how many digits d has after its point.
func (d Decimal) Scale() int {
	return int(d.scale)
}

// Add returns d + other, with the larger of their scales.
func (d Decimal) Add(other Decimal) Decimal {
	scale := max(d.scale, other.scale)

	return Decimal{new(big.Int).Add(d.rescaled(scale), other.rescaled(scale)), scale}
}

// Sub returns d - other, with the larger of their scales.
func (d Decimal) Sub(other Decimal) Decimal {
	scale := max(d.scale, other.scale)

	return Decimal{new(big.Int).Sub(d.rescaled(scale), other.rescaled(scale)), scale}
}

// Mul returns d × other, exactly, with the sum of their scales.
func (d Decimal) Mul(other Decimal) Decimal {
	return Decimal{new(big.Int).Mul(d.int(), other.int()), d.scale + other.scale}
}

// Div returns d ÷ other, rounded half away from zero to places digits after
// the point. It panics when other is zero, as integer division does, so
// check a divisor that comes from input first.
func (d Decimal) Div(other Decimal, places int) Decimal {
	if other.IsZero() {
		panic("numeric: division by zero")
	}
	places = max(places, 0)
	numerator, denominator := new(big.Int).Set(d.int()), new(big.Int).Set(other.int())
	if shift := places - int(d.scale) + int(other.scale); shift >= 0 {
		numerator.Mul(numerator, pow10(shift))
	} else {
		denominator.Mul(denominator, pow10(-shift))
	}

	return Decimal{divRound(numerator, denominator), int32(places)}
}

// divRound returns n ÷ d rounded half away from zero.
func divRound(n, d *big.Int) *big.Int {
	quotient, remainder := new(big.Int).QuoRem(n, d, new(big.Int))
	twice := new(big.Int).Abs(remainder)
	twice.Lsh(twice, 1)
	if twice.CmpAbs(d) >= 0 {
		quotient.Add(quotient, big.NewInt(int64(n.Sign()*d.Sign())))
	}

	return quotient
}

// Round returns d rounded half away from zero to places digits after the
// point, adding zeros when d has fewer, so Round(2) of 1.005 is 1.01 and of
// 1.5 is 1.50.
func (d Decimal) Round(places int) Decimal {
	places = max(places, 0)
	if int32(places) >= d.scale {
		return Decimal{d.rescaled(int32(places)), int32(places)}
	}

	return Decimal{divRound(d.int(), pow10(int(d.scale)-places)), int32(places)}
}

// Neg returns -d.
func (d Decimal) Neg() Decimal {
	return Decimal{new(big.Int).Neg(d.int()), d.scale}
}

// Abs returns d without its sign.
func (d Decimal) Abs() Decimal {
	return Decimal{new(big.Int).Abs(d.int()), d.scale}
}

// Sign returns -1 when d is negative, 0 when it's zero, and 1 when it's
// positive.
func (d Decimal) Sign() int {
	return d.int().Sign()
}

// IsZero reports whether d is zero, at any scale.
func (d Decimal) IsZero() bool {
	return d.Sign() == 0
}

// Cmp returns -1 when d is less than other, 0 when they're equal, and 1
// when d is greater. Scale doesn't matter, so 1.5 equals 1.50.
func (d Decimal) Cmp(other Decimal) int {
	scale := max(d.scale, other.scale)

	return d.rescaled(scale).Cmp(other.rescaled(scale))
}

// Equal reports whether d and other are the same number, at any scale.
func (d Decimal) Equal(other Decimal) bool {
	return d.Cmp(other) == 0
}

// Float64 returns the float64 nearest to d.
func (d Decimal) Float64() float64 {
	f, _ := strconv.ParseFloat(d.String(), 64)

	return f
}

// String returns d with all its digits after the point, such as "19.90",
// and no exponent.
func (d Decimal) String() string {
	digits := new(big.Int).Abs(d.int()).String()
	sign := ""
	if d.Sign() < 0 {
		sign = "-"
	}
	if d.scale == 0 {
		return sign + digits
	}
	if pad := int(d.scale) + 1 - len(digits); pad > 0 {
		digits = strings.Repeat("0", pad) + digits
	}
	point := len(digits) - int(d.scale)

	return sign + digits[:point] + "." + digits[point:]
}

// GoString returns d as the Go code that makes it, such as
// numeric.MustParse("19.90"), so %#v, a test's failure, and a view's dump
// show its number.
func (d Decimal) GoString() string {
	return `numeric.MustParse("` + d.String() + `")`
}

// MarshalText returns d as [Decimal.String] writes it.
func (d Decimal) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText reads a decimal as [Parse] does, such as from a form field.
func (d *Decimal) UnmarshalText(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}
	*d = parsed

	return nil
}

// MarshalJSON returns d as a JSON string, such as "19.99", so a client that
// reads JSON numbers as floats keeps every digit.
func (d Decimal) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON reads a JSON string or number, such as "19.99" or 19.99.
// JSON null leaves d as it is.
func (d *Decimal) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if string(data) == "null" {
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		data = []byte(text)
	}

	return d.UnmarshalText(data)
}

// Value writes d to a column as text, which every database converts to its
// decimal type exactly.
func (d Decimal) Value() (driver.Value, error) {
	return d.String(), nil
}

// Scan reads a column: the text or bytes that NUMERIC and DECIMAL columns
// return, or the integer or float that SQLite returns. A float keeps the
// shortest digits that read back as the same float. NULL is an error, so
// scan a column that may be NULL into a *Decimal.
func (d *Decimal) Scan(src any) error {
	switch src := src.(type) {
	case string:
		return d.UnmarshalText([]byte(src))
	case []byte:
		return d.UnmarshalText(src)
	case int64:
		*d = FromInt(src)
		return nil
	case float64:
		return d.UnmarshalText([]byte(strconv.FormatFloat(src, 'f', -1, 64)))
	case nil:
		return fmt.Errorf("numeric: the column is NULL, which a Decimal can't hold: scan it into a *numeric.Decimal")
	}

	return fmt.Errorf("numeric: a Decimal can't hold the column's %T", src)
}
