// Package number formats numbers for people to read: counts with
// thousands separators, prices, file sizes, and ranks.
//
//	number.Format(1234567.891, 2)   // 1,234,567.89
//	number.Currency(1999.5, "USD")  // $1,999.50
//	number.FileSize(1536)           // 1.5 KB
//	number.Abbreviate(1_250_000)    // 1.3M
//	number.Ordinal(22)              // 22nd
//
// The formats are English ones, with a comma between thousands and a
// period before decimals.
package number

import (
	"math"
	"strconv"
	"strings"
)

// A Number is any integer or floating-point type, so a model's int64 total
// and a float64 average format alike.
type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 |
		~float32 | ~float64
}

// Format returns n with commas between thousands, rounded to the number of
// decimals given, or to none: Format(1234.5) is "1,235", and
// Format(1234.5, 2) is "1,234.50".
func Format[N Number](n N, decimals ...int) string {
	places := 0
	if len(decimals) > 0 {
		places = decimals[0]
	}
	// Halves round away from zero, as PHP's number_format does, not to even
	// as strconv does, so 1234.5 is 1,235.
	scale := math.Pow10(places)
	text := strconv.FormatFloat(math.Round(float64(n)*scale)/scale, 'f', places, 64)

	sign := ""
	if text[0] == '-' {
		sign, text = "-", text[1:]
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")

	var b strings.Builder
	b.WriteString(sign)
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	if hasFraction {
		b.WriteString("." + fraction)
	}

	return b.String()
}

// symbols are the signs of the currencies that Currency writes before the
// amount. Other currencies show their code, as in "1,999.50 CHF".
var symbols = map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥", "CAD": "CA$", "AUD": "A$"}

// Currency returns an amount of money, with two decimals and the
// currency's sign: Currency(1999.5, "USD") is "$1,999.50". For an amount
// in cents, as most models store money, use Cents.
func Currency[N Number](amount N, currency string) string {
	text := Format(math.Abs(float64(amount)), 2)
	sign := ""
	if amount < 0 {
		sign = "-"
	}
	if symbol, ok := symbols[strings.ToUpper(currency)]; ok {
		return sign + symbol + text
	}

	return sign + text + " " + strings.ToUpper(currency)
}

// Cents returns an amount of money stored in cents: Cents(199950, "USD")
// is "$1,999.50".
func Cents[N ~int | ~int32 | ~int64](cents N, currency string) string {
	return Currency(float64(cents)/100, currency)
}

// FileSize returns a number of bytes in the largest unit that keeps it
// above one, with up to one decimal: FileSize(1536) is "1.5 KB".
func FileSize[N Number](bytes N) string {
	return scaled(float64(bytes), 1024, []string{" B", " KB", " MB", " GB", " TB", " PB"})
}

// Abbreviate returns a large number with a letter for its size, and up to
// one decimal: Abbreviate(1_250_000) is "1.3M", and Abbreviate(950) is
// "950".
func Abbreviate[N Number](n N) string {
	return scaled(float64(n), 1000, []string{"", "K", "M", "B", "T"})
}

func scaled(n, step float64, units []string) string {
	unit := 0
	for math.Abs(n) >= step && unit < len(units)-1 {
		n /= step
		unit++
	}
	text := strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64)

	return text + units[unit]
}

// Percentage returns a percentage, rounded to the number of decimals given,
// or to none: Percentage(87.25) is "87%", and Percentage(87.25, 1) is
// "87.3%".
func Percentage[N Number](n N, decimals ...int) string {
	return Format(n, decimals...) + "%"
}

// Ordinal returns a whole number as a rank: 1st, 2nd, 3rd, 4th, 11th, 22nd.
func Ordinal[N ~int | ~int32 | ~int64 | ~uint | ~uint32 | ~uint64](n N) string {
	suffix := "th"
	if mod100 := int64(n) % 100; mod100 < 11 || mod100 > 13 {
		switch int64(n) % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}

	return strconv.FormatInt(int64(n), 10) + suffix
}
