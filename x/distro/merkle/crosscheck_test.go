package merkle_test

import (
	"os/exec"
	"regexp"
	"testing"
)

// TestCrosscheck runs testdata/crosscheck.py, the independent Python check of
// the golden vectors, and requires its success line. It skips when python3
// is not on the PATH.
func TestCrosscheck(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not on the PATH: the golden vectors are not cross-checked")
	}
	out, err := exec.Command(python, "-I", "testdata/crosscheck.py", "testdata/vectors.json").CombinedOutput()
	if err != nil {
		t.Fatalf("crosscheck.py failed: %v\n%s", err, out)
	}
	if !regexp.MustCompile(`(?m)^OK: all [0-9]+ checks match$`).Match(out) {
		t.Fatalf("crosscheck.py did not report success:\n%s", out)
	}
}
