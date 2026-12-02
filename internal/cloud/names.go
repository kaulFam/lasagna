package cloud

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
)

// A new cloud machine's default name: an adjective and a pasta, since this
// is Lasagna ("crispy-rigatoni"). Every name is lowercase letters and
// hyphens, so it's a valid sandbox name and label everywhere.
var (
	nameAdjectives = []string{
		"al-dente", "bubbly", "buttery", "cheesy", "crispy", "creamy", "fiery", "fresh", "garlicky", "golden",
		"hearty", "herby", "lemony", "molten", "nutty", "peppery", "rustic", "saucy", "silky", "smoky",
		"spicy", "steamy", "sunny", "toasty", "zesty",
	}
	namePastas = []string{
		"bucatini", "cannelloni", "capellini", "conchiglie", "ditalini", "farfalle", "fettuccine", "fusilli", "gemelli", "gnocchi",
		"lasagna", "linguine", "macaroni", "orecchiette", "orzo", "pappardelle", "penne", "radiatori", "ravioli", "rigatoni",
		"rotini", "spaghetti", "tagliatelle", "tortellini", "ziti",
	}
)

var validName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// PastaName picks a name no machine in taken has. Once every pair is used,
// it adds a number to one ("crispy-rigatoni-2").
func PastaName(taken map[string]bool, r *rand.Rand) string {
	if r == nil {
		r = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	total := len(nameAdjectives) * len(namePastas)
	start := r.IntN(total)
	for i := 0; i < total; i++ {
		k := (start + i) % total
		n := nameAdjectives[k/len(namePastas)] + "-" + namePastas[k%len(namePastas)]
		if !taken[n] {
			return n
		}
	}
	base := nameAdjectives[start/len(namePastas)] + "-" + namePastas[start%len(namePastas)]
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s-%d", base, i); !taken[n] {
			return n
		}
	}
}

// CleanName makes a typed name valid: lowercase, with anything but letters
// and digits turned into single hyphens. Empty when nothing is left.
func CleanName(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(strings.TrimSpace(s)) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// ValidName reports whether a name is lowercase letters, digits and single
// hyphens.
func ValidName(s string) bool { return validName.MatchString(s) }
