package types

import authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

// ModuleAccountPermissions returns the permissions a chain's app gives the
// distro module account in its module account permissions (Technical
// reference 16; plan section 10). A module cannot grant itself permissions,
// so each app sets them in its wiring from this list:
//
//   - Minter, always: rewards are minted on claim (D-65). NewKeeper refuses
//     to build the keeper without it.
//   - Burner, only when burn is true: a chain whose slashed challenge bonds
//     may be burned (D-139). Without it, choosing the burn destination is
//     refused when the parameters are written.
//
// The design names this list distrotypes.ModuleAccountPermissions; it is a
// function here because the Burner permission is each chain's choice.
// Every call returns a new slice.
func ModuleAccountPermissions(burn bool) []string {
	if burn {
		return []string{authtypes.Minter, authtypes.Burner}
	}
	return []string{authtypes.Minter}
}
