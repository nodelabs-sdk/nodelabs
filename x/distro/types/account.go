package types

import authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

// BondAccountName is the module account that holds the bonds of challenges
// not yet ruled on (D-226). The distro module account, ModuleName, mints and
// pays rewards and never holds a bond, so a mistake in paying rewards cannot
// use a challenger's bond.
const BondAccountName = ModuleName + "_bonds"

// ModuleAccountPermissions returns the module's two accounts and the
// permissions a chain's app gives each in its module account permissions
// (Technical reference 16, D-226). A module cannot grant itself permissions,
// so each app adds both entries to its wiring from this map:
//
//   - distro: Minter, always. Rewards are minted on claim (D-65). NewKeeper
//     refuses to build the keeper without it.
//   - distro_bonds: Burner only when burn is true, for a chain whose slashed
//     challenge bonds may be burned (D-139); otherwise no permission.
//     NewKeeper refuses to build the keeper without the entry. Without
//     Burner, choosing the burn destination is refused when the parameters
//     are written.
//
// The design names this list distrotypes.ModuleAccountPermissions; it is a
// function here because the Burner permission is each chain's choice.
// Every call returns a new map with new slices.
func ModuleAccountPermissions(burn bool) map[string][]string {
	bonds := []string{}
	if burn {
		bonds = append(bonds, authtypes.Burner)
	}
	return map[string][]string{
		ModuleName:      {authtypes.Minter},
		BondAccountName: bonds,
	}
}
