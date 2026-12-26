package selfupdate

import "testing"

func TestCompareSemverSimple(t *testing.T) {
	if CompareSemverSimple("1.2.1", "1.3.0") >= 0 {
		t.Fatal("expected 1.2.1 < 1.3.0")
	}
	if CompareSemverSimple("v1.3.0", "1.3.0") != 0 {
		t.Fatal("expected v1.3.0 == 1.3.0")
	}
	if CompareSemverSimple("2.0.0", "1.9.9") <= 0 {
		t.Fatal("expected 2.0.0 > 1.9.9")
	}
}
