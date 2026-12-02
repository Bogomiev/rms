package services

import (
	"strings"
	"testing"
)

func TestSearchBarcodes(t *testing.T) {
	for query, want := range map[string]string{
		// A weighed label: itself, the 1C template and the PLU; a wrong check digit is an ordinary barcode.
		"2254321012343": "2254321012343,2_5432100000_,54321,54321",
		"2254321012344": "2254321012344",
		"4601234567893": "4601234567893",
		// A PLU typed by hand, with or without leading zeros.
		"87":     "87,2_0008700000_,00087",
		"00087":  "00087,2_0008700000_,87",
		"07":     "07,2_0000700000_,00007,7",
		"00000":  "00000,2_0000000000_,0",
		"чай":    "чай",
		"123456": "123456",
	} {
		if got := strings.Join(SearchBarcodes(query), ","); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
}
