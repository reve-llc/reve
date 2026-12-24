// Package reconciliation conserves bank amounts across property splits.
package reconciliation

import (
	"errors"
	"strings"

	"github.com/reve-llc/reve/server/agreement"
)

type Split struct {
	Property string `json:"property"`
	Owner    string `json:"owner"`
	Category string `json:"category"`
	Evidence string `json:"evidence"`
	Bill     string `json:"bill"`
	Amount   int64  `json:"amount"`
	Percent  int64  `json:"percent"`
}

func Normalize(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

// Allocate accepts either absolute minor units or basis points. Cumulative
// rounding puts the last cent on a deterministic line, even for thirds.
func Allocate(total int64, parts []Split) ([]Split, error) {
	invalid := errors.New("allocations must cover the exact amount or 100%")
	if total < 0 {
		total = -total
	}
	if total <= 0 || total > agreement.Max || len(parts) == 0 || len(parts) > 100 {
		return nil, invalid
	}
	out := append([]Split(nil), parts...)
	var sum, bps int64
	for n, p := range parts {
		if p.Percent > 0 {
			if p.Percent > 10000 || p.Amount != 0 || parts[0].Percent == 0 {
				return nil, invalid
			}
			bps += p.Percent
			if bps > 10000 {
				return nil, invalid
			}
			p.Amount = (total*bps+5000)/10000 - sum
		} else if parts[0].Percent != 0 || p.Percent < 0 {
			return nil, invalid
		}
		if p.Amount <= 0 || p.Amount > total {
			return nil, invalid
		}
		sum += p.Amount
		out[n].Amount = p.Amount
	}
	if sum != total || bps != 0 && bps != 10000 {
		return nil, invalid
	}
	return out, nil
}
