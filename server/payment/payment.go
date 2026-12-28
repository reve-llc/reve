// Package payment evaluates standing authorizations against immutable invoices.
package payment

import "strings"

type Rule struct {
	Supplier    string `json:"supplier"`
	Beneficiary string `json:"beneficiary"`
	Category    string `json:"category"`
	Currency    string `json:"currency"`
	Start       string `json:"start"`
	End         string `json:"end"`
	Limit       int64  `json:"limit"`
	Cumulative  int64  `json:"cumulative"`
}

func SupplierName(s string) string { return strings.Join(strings.Fields(s), " ") }

func (r Rule) Allows(supplier, beneficiary, category, currency, day string, cost, used int64) bool {
	return SupplierName(supplier) == SupplierName(r.Supplier) && beneficiary == r.Beneficiary && category == r.Category && currency == r.Currency && day >= r.Start && day <= r.End && cost > 0 && cost <= r.Limit && used >= 0 && cost <= r.Cumulative-used
}
