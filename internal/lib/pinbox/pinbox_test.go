package pinbox

import "testing"

func TestBox(t *testing.T) {
	b := New("secret")
	sealed, err := b.Seal("01234")
	if err != nil || sealed == "" {
		t.Fatalf("seal %q %v", sealed, err)
	}
	if again, _ := b.Seal("01234"); again == sealed {
		t.Fatal("same nonce twice")
	}
	if pin, err := b.Open(sealed); err != nil || pin != "01234" {
		t.Fatalf("open %q %v", pin, err)
	}
	if _, err := New("other").Open(sealed); err == nil {
		t.Fatal("opened with another key")
	}
	if _, err := b.Open("bad"); err == nil {
		t.Fatal("opened garbage")
	}
	if s, err := New("").Seal("1"); s != "" || err != nil {
		t.Fatalf("no key sealed %q %v", s, err)
	}
	pin, _ := NewPIN(5)
	tok, _ := NewToken()
	if len(pin) != 5 || len(tok) != 32 {
		t.Fatalf("pin %q token %q", pin, tok)
	}
}
