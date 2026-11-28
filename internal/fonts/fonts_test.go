package fonts

import "testing"

func TestGetAllAndFallback(t *testing.T) {
	for _, n := range append(Names, "", "Unknown") {
		f, err := Get(n)
		if err != nil || f == nil {
			t.Fatalf("Get(%q) = %v, %v", n, f, err)
		}
	}
	r, _ := Get(Regular)
	if u, _ := Get("Unknown"); u != r {
		t.Error("unknown name should fall back to Regular")
	}
	if b, _ := Get(Bold); b == r {
		t.Error("Bold should differ from Regular")
	}
}
