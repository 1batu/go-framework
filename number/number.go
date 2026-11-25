// Package number formats numbers for people to read: counts with
// thousands separators, prices, file sizes, and ranks.
//
//	number.Format(1234567.891, 2)   // 1,234,567.89
//	number.Currency(1999.5, "USD")  // $1,999.50
//	number.Currency(1999, "JPY")    // ¥1,999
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
	text := strconv.FormatFloat(round(float64(n), places), 'f', places, 64)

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

// zeroDecimal are the currencies that have no minor unit, such as the yen,
// whose amounts Currency writes without decimals.
var zeroDecimal = map[string]bool{
	"BIF": true, "CLP": true, "DJF": true, "GNF": true, "ISK": true, "JPY": true, "KMF": true, "KRW": true,
	"PYG": true, "RWF": true, "UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true, "XPF": true,
}

// Currency returns an amount of money, with the currency's sign and two
// decimals: Currency(1999.5, "USD") is "$1,999.50". A currency without a
// minor unit, such as the yen, has no decimals: Currency(1999, "JPY") is
// "¥1,999". For an amount in cents, as most models store money, use Cents.
func Currency[N Number](amount N, currency string) string {
	currency = strings.ToUpper(currency)
	text := Format(amount, decimals(currency))
	sign := ""
	if unsigned, ok := strings.CutPrefix(text, "-"); ok {
		sign, text = "-", unsigned
	}
	if symbol, ok := symbols[currency]; ok {
		return sign + symbol + text
	}

	return sign + text + " " + currency
}

// Cents returns an amount of money stored in the currency's smallest unit,
// such as cents: Cents(199950, "USD") is "$1,999.50". A currency without a
// minor unit, such as the yen, is stored in whole units, so
// Cents(1999, "JPY") is "¥1,999".
func Cents[N ~int | ~int32 | ~int64](cents N, currency string) string {
	return Currency(float64(cents)/math.Pow10(decimals(strings.ToUpper(currency))), currency)
}

func decimals(currency string) int {
	if zeroDecimal[currency] {
		return 0
	}

	return 2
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

	return strconv.FormatFloat(round(n, 1), 'f', -1, 64) + units[unit]
}

// round rounds n to places decimals. Halves round away from zero, as PHP's
// number_format does, not to even as strconv does, so 1234.5 is 1,235. A
// negative number that rounds to zero is zero, without a minus sign.
func round(n float64, places int) float64 {
	scale := math.Pow10(places)
	rounded := math.Round(n*scale) / scale
	if rounded == 0 {
		return 0
	}

	return rounded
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
