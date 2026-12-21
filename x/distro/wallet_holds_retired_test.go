package distro_test

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// walletHoldName matches every name and text of the wallet holds the module
// no longer has (D-204): the messages, their queries, events, errors, store,
// actions, reason, limit and CLI commands.
var walletHoldName = regexp.MustCompile(`(?i)wallet_?holds?|wallet_?held|wallet_?released|hold_?wallets|release_?wallets|` +
	`wallet\.(hold|release)\b|wallets_?per_?hold|wallet-holds?\b|hold-wallets|release-wallets|` +
	`Err(NoWallets|DuplicateWallet|TooManyWallets)`)

// TestNoWalletHoldsRemain reads the module's Go source outside tests
// (generated code included), the app's, the API module's distro code, the
// distro protos outside comments and reserved lines, and the testnet
// script outside comments, and fails if any name or string still names a
// wallet hold. Go comments are not read: they may say what was retired.
// The protos, the app, the API module and the script are outside this
// module and are read when the module is tested inside the repository.
func TestNoWalletHoldsRemain(t *testing.T) {
	var found []string
	goRoots := []string{"."}
	for _, other := range []string{"../../app", "../../api/distro"} {
		if _, err := os.Stat(other); err == nil {
			goRoots = append(goRoots, other)
		}
	}
	for _, root := range goRoots {
		require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				var s string
				switch v := n.(type) {
				case *ast.Ident:
					s = v.Name
				case *ast.BasicLit:
					if v.Kind != token.STRING {
						return true
					}
					u, err := strconv.Unquote(v.Value)
					if err != nil {
						return true
					}
					s = u
				default:
					return true
				}
				if walletHoldName.MatchString(s) {
					found = append(found, fset.Position(n.Pos()).String()+": "+s)
				}
				return true
			})
			return nil
		}))
	}

	scan := func(path, comment string, skip func(string) bool) {
		f, err := os.Open(path)
		if os.IsNotExist(err) {
			return
		}
		require.NoError(t, err)
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for n := 1; sc.Scan(); n++ {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, comment) || skip(line) {
				continue
			}
			if walletHoldName.MatchString(line) {
				found = append(found, path+":"+strconv.Itoa(n)+": "+line)
			}
		}
		require.NoError(t, sc.Err())
	}
	if protos, err := filepath.Glob("../../proto/distro/v2/*.proto"); err == nil {
		for _, p := range protos {
			scan(p, "//", func(line string) bool { return strings.HasPrefix(line, "reserved ") })
		}
	}
	scan("../../scripts/testnet.sh", "#", func(string) bool { return false })

	require.Empty(t, found, "wallet holds still named:\n%s", strings.Join(found, "\n"))
	// The pattern itself catches what it is meant to.
	for _, s := range []string{"MsgHoldWallets", "MsgReleaseWallets", "WalletHolds", "QueryWalletHoldRequest", "EventWalletHeld",
		"wallet.hold", "wallet.release", "claim.wallet_hold", "max_wallets_per_hold_msg", "MaxWalletsPerHoldMsg",
		"ErrWalletHoldNotFound", "ErrNoWallets", "ErrDuplicateWallet", "ErrTooManyWallets", "hold-wallets", "wallet-hold"} {
		require.Regexp(t, walletHoldName, s)
	}
	for _, s := range []string{"wallet.create", "wallet.example", "holding", "wallets", "network.wallet.freeze"} {
		require.NotRegexp(t, walletHoldName, s)
	}
}
