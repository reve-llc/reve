// Package accounting builds signed journal vouchers in minor units.
package accounting

import (
	"errors"
	"github.com/reve-llc/reve/server/agreement"
)

type Voucher struct{ Bank, Deduction, Rate, Fee, OwnerDelta int64 }

func Calculate(kind, category string, bank, deduction int64, t agreement.Terms) (Voucher, error) {
	v := Voucher{Bank: bank, Deduction: deduction}
	invalid := errors.New("check transaction direction, deduction and agreement")
	if bank == 0 || bank > agreement.Max || bank < -agreement.Max || deduction < 0 || deduction > agreement.Max || deduction != 0 && kind != "booking" {
		return v, invalid
	}
	switch kind {
	case "transfer", "card repayment":
		if category != kind {
			return v, invalid
		}
		return v, nil
	case "expense", "reimbursement":
		if bank >= 0 {
			return v, invalid
		}
		v.Rate = t.Rate(category, false)
		v.Fee = agreement.Fee(-bank, v.Rate)
	case "booking", "income":
		if bank <= 0 {
			return v, invalid
		}
		v.Rate = t.Rate(category, true)
		v.Fee = agreement.Fee(bank+deduction, v.Rate)
	case "opening", "refund", "contribution", "distribution":
		if kind == "distribution" && bank > 0 || kind == "contribution" && bank < 0 {
			return v, invalid
		}
	default:
		return v, invalid
	}
	v.OwnerDelta = bank - v.Fee
	return v, nil
}
