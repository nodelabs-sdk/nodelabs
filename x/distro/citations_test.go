package distro_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// archivedCitation matches requirement and question ids from the archived
// specification (DV2.R…, O-, S-, I-, F-25, section marks) and the old
// "gasless" name. Comments cite current decisions (D-1 to D-170, D-172 to
// D-207 and D-221 to D-225, the design of 2026-12-28, less D-149,
// deprecated, and D-196, superseded) or describe the rule in words; D-149,
// D-171, D-196, D-208 to D-220 (apps and reporting) and decision numbers
// from D-226 on are not current decisions of this module.
var archivedCitation = regexp.MustCompile(`DV2\.|\b[OSI]-[0-9]+\b|\bD-(149|171|196|20[89]|21[0-9]|220|22[6-9]|2[3-9][0-9]|[3-9][0-9]{2})\b|\bF-25\b|§|[Ss]pecification|[Gg]asless`)

// TestNoArchivedCitations fails if a source file of this module, one of its
// protos, or one of the app's distro files cites an archived requirement.
// The protos and the app's files are outside this module and are checked
// when the module is tested inside the repository.
func TestNoArchivedCitations(t *testing.T) {
	roots := []string{"."}
	for _, other := range []string{"../../proto/distro", "../../app/distro_limits.go", "../../app/distro_types.go",
		"../../app/distro_test.go", "../../app/distro_tally_test.go", "../../app/distro_vote_test.go",
		"../../app/distro_vote_measure_test.go"} {
		if _, err := os.Stat(other); err == nil {
			roots = append(roots, other)
		}
	}
	var found []string
	for _, root := range roots {
		require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := filepath.Ext(path)
			if ext != ".go" && ext != ".proto" && ext != ".py" && ext != ".md" {
				return nil
			}
			if strings.HasSuffix(path, "citations_test.go") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(b), "\n") {
				if archivedCitation.MatchString(line) {
					found = append(found, path+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
				}
			}
			return nil
		}))
	}
	require.Empty(t, found, "archived citations:\n%s", strings.Join(found, "\n"))
}
