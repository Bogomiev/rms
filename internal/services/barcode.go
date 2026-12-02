package services

import (
	"strconv"
	"strings"
)

// BarcodeCandidates are the barcodes to look a scanned code up by. A weighed barcode — EAN-13 starting with 2
// with a valid check digit: 2X PPPPP WWWWW C — is looked up by itself, the 1C template 2_PPPPP00000_ and the PLU
// (with and without leading zeros), and carries the weight in kg (as the store screens parse it).
func BarcodeCandidates(code string) ([]string, float64) {
	if len(code) == 13 && code[0] == '2' && digits(code) && validEAN13(code) {
		grams, _ := strconv.Atoi(code[7:12])
		return append([]string{code}, pluBarcodes(code[2:7])...), float64(grams) / 1000
	}
	return []string{code}, 0
}

// SearchBarcodes are the barcodes a typed or scanned search query matches: the query itself, for a weighed
// barcode also its PLU (see BarcodeCandidates), and a PLU typed by hand (up to 5 digits) as 1C keeps it —
// the 1C template 2_PPPPP00000_ and the PLU with and without leading zeros.
func SearchBarcodes(query string) []string {
	if len(query) <= 5 && digits(query) {
		plu := strings.Repeat("0", 5-len(query)) + query
		return unique(append([]string{query}, pluBarcodes(plu)...))
	}
	codes, _ := BarcodeCandidates(query)
	return codes
}

// pluBarcodes are the barcodes 1C keeps a weighed product by for a 5-digit PLU.
func pluBarcodes(plu string) []string {
	short := strings.TrimLeft(plu, "0")
	if short == "" {
		short = "0"
	}
	return []string{"2_" + plu + "00000_", plu, short}
}

func unique(codes []string) []string {
	out := codes[:0]
	for _, c := range codes {
		dup := false
		for _, o := range out {
			dup = dup || o == c
		}
		if !dup {
			out = append(out, c)
		}
	}
	return out
}

func digits(code string) bool {
	return code != "" && strings.Trim(code, "0123456789") == ""
}

func validEAN13(code string) bool {
	sum := 0
	for i := 0; i < 12; i++ {
		d := int(code[i] - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return (10-sum%10)%10 == int(code[12]-'0')
}
