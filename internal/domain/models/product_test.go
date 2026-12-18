package models

import "testing"

func TestProductName(t *testing.T) {
	for in, want := range map[string]string{
		"$$$ горбуша фарш ": "горбуша фарш ",
		`$$$"LOL" Печенье`:  `"LOL" Печенье`,
		"$Арахис":           "Арахис",
		"$$$":               "",
		"  $$$Кета":         "Кета",
		"Чай $ зелёный":     "Чай $ зелёный",
		" Чай":              " Чай",
		"":                  "",
		"***Брокколи с/м":   "Брокколи с/м",
		"$$$*Квас":          "Квас",
		" * $ Кета":         "Кета",
		"Лоток 260*177*27":  "Лоток 260*177*27",
	} {
		if got := ProductName(in); got != want {
			t.Errorf("ProductName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{"$$$ Икра": true, "  $$$Кета": true, "Горбуша $$$$ старая": true, "$Арахис": false, "Сельдь $$ пряная": false, "Чай": false, "*$$$Квас": true, "***Брокколи": false} {
		if got := ProductArchived(in); got != want {
			t.Errorf("ProductArchived(%q) = %v, want %v", in, got, want)
		}
	}
}
