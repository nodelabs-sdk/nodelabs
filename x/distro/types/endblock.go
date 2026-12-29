package types

import (
	"fmt"
	"slices"
)

// GovModuleName is the Governance Module's name, which the module must come
// after in the app's EndBlock order.
const GovModuleName = "gov"

// ValidateEndBlockerOrder checks an app's EndBlock order for the module
// (Technical reference 8.7, D-222): it lists the module, after the Governance
// Module. A passed proposal can include a claim, and runs at the end of a
// block; DistributionsToClose is emptied after the block, so a distribution
// added to it after the module's end-of-block step would never be closed. An
// app calls it with the order it gives SetOrderEndBlockers, before building
// the module manager's order, and does not start if it fails. The Cosmos
// SDK's module manager also refuses an order that leaves out a module with
// an EndBlock. An app without the Governance Module needs only to list the
// module. Any other module of the app that runs messages at the end of a
// block must come before it too; this check cannot know them.
func ValidateEndBlockerOrder(order []string) error {
	at := slices.Index(order, ModuleName)
	if at < 0 {
		return fmt.Errorf("the EndBlock order does not list the %s module: it closes, at the end of each block, the distributions whose last reward was claimed in it", ModuleName)
	}
	if gov := slices.Index(order, GovModuleName); gov > at {
		return fmt.Errorf("the EndBlock order lists the %s module before the %s module: a passed proposal can include a claim, so %s must come after %s", ModuleName, GovModuleName, ModuleName, GovModuleName)
	}
	return nil
}
