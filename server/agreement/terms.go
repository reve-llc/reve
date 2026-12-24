// Package agreement calculates the charge under one confirmed version.
package agreement

import "slices"

type Terms struct {
	Markup     int64    `json:"markup"`
	Management int64    `json:"management"`
	Limit      int64    `json:"limit"`
	Categories []string `json:"categories"`
	Exclusions []string `json:"exclusions"`
	Support    string   `json:"support"`
	Terminated bool     `json:"terminated"`
}

func (t Terms) Valid() bool {
	return t.Support != "" && t.Limit >= 0 && t.Limit <= Max && t.Markup >= 0 && t.Markup <= 10000 && t.Management >= 0 && t.Management <= 10000
}

// Allow room for basis-point multiplication, rounding and grouped totals.
const Max int64 = 100_000_000_000

func (t Terms) Rate(category string, income bool) int64 {
	if slices.Contains(t.Exclusions, category) || len(t.Categories) > 0 && !slices.Contains(t.Categories, category) {
		return 0
	}
	if income {
		return t.Management
	}
	return t.Markup
}
func Fee(base, rate int64) int64 { return (base*rate + 5000) / 10000 }
