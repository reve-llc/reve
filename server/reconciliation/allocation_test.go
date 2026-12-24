package reconciliation

import "testing"

func TestRoundingAndConservation(t *testing.T) {
	for _, total := range []int64{3, 101, 10001, 99999999999} {
		parts, err := Allocate(-total, []Split{{Percent: 3333}, {Percent: 3333}, {Percent: 3334}})
		if err != nil || parts[0].Amount+parts[1].Amount+parts[2].Amount != total {
			t.Fatal(total, parts, err)
		}
	}
	for _, invalid := range [][]Split{{{Percent: 9999}}, {{Amount: 99}}, {{Percent: 6000}, {Amount: 40}}, {{Amount: -100}}, {{Percent: 10000, Amount: 100}}} {
		if _, err := Allocate(100, invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}
