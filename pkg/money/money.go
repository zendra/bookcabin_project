// Package money holds currency helpers.
package money

import "strconv"

// IDR is the ISO 4217 code of the Indonesian rupiah, the only currency in scope.
const IDR = "IDR"

// Format formats an amount for display, e.g. "Rp 1.250.000".
func Format(amount int64, currency string) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	return sign + symbol(currency) + " " + groupThousands(amount)
}

// symbol returns the display symbol of a currency, or its code when we have none.
func symbol(currency string) string {
	if currency == IDR {
		return "Rp"
	}
	return currency
}

// groupThousands puts a dot between every 3 digits, e.g. 1250000 → "1.250.000".
func groupThousands(n int64) string {
	digits := strconv.FormatInt(n, 10)
	formatted := ""

	groupDigit := 0
	for i := len(digits) - 1; i >= 0; i-- {
		if groupDigit == 3 {
			formatted = "." + formatted
			groupDigit = 0
		}
		formatted = string(digits[i]) + formatted
		groupDigit++
	}
	return formatted
}
