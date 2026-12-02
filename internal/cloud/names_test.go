package cloud

import (
	"math/rand/v2"
	"testing"
)

// Names are valid, never one already taken, and still unique once every
// adjective and pasta pair is used.
func TestPastaNames(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	taken := map[string]bool{}
	total := len(nameAdjectives) * len(namePastas)
	for i := 0; i < total+5; i++ {
		n := PastaName(taken, r)
		if !ValidName(n) {
			t.Fatalf("%q isn't a valid name", n)
		}
		if taken[n] {
			t.Fatalf("%q given twice", n)
		}
		taken[n] = true
	}
	if CleanName("  My Box!! 2 ") != "my-box-2" || CleanName("***") != "" {
		t.Fatalf("CleanName: %q %q", CleanName("  My Box!! 2 "), CleanName("***"))
	}
}
