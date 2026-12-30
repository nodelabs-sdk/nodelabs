package types

import (
	"context"
	"strings"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// A network's version of the module can add two things in its own code,
// passed to the keeper when the app is built: a claim check that can refuse
// a reward (D-179), and its own actions for its own protected messages
// (D-182). Neither is stored.

// ClaimCheck is a network's own claim check (D-179). It is optional: a
// network passes nil for none, and then every valid reward that is not paid
// yet can be paid: the module has no condition of its own that makes a
// reward ineligible. Wallet holds are one use for it: the module has none of
// its own (D-204).
//
// It runs once for each valid reward of a claim that is not already paid.
// It reads current state, so a refused reward can be claimed later,
// once the check passes. It can only refuse: it cannot change the amount or
// who is paid. It runs on a copy of state that is thrown away, so nothing it
// writes is kept and no event it emits is kept either; the gas it uses
// counts. A panic in it is not caught.
type ClaimCheck interface {
	// Reasons returns every reason CheckClaim can give, so a claim can name
	// them in skip (D-180). NewKeeper reads it once and refuses, with
	// ErrInvalidConfig, a reason that breaks the naming rule, is longer
	// than MaxSkipReasonBytes (ValidateClaimReasons) or is listed twice. Each
	// should start with the network's name, for example
	// "example.claim.not_released" (D-183).
	Reasons() []string

	// CheckClaim returns why the reward cannot be paid now, or none if it
	// can. The module reports them as given, in the order given; a reason
	// that Reasons did not list fails the message with
	// ErrInvalidConfig. An error means the check itself failed: the
	// whole message fails with it, whatever the sender chose to skip, so
	// the module never pays a reward it could not check.
	CheckClaim(ctx context.Context, reward ClaimReward) (reasons []string, err error)
}

// ClaimReward is a valid reward that is not paid yet, as the claim check
// sees it (D-179).
type ClaimReward struct {
	DistributionType string
	// Day is the distribution's date, as a Unix day number.
	Day uint32
	// Algorithm is the one named by the distribution's approved summary,
	// whose definitions the claim was checked against.
	Algorithm  uint32
	RewardType string
	Recipient  sdk.AccAddress
	Amount     math.Int
	// Attributes are the reward's attribute values by field name, as the
	// claim sent them (each in its kind's one text form). An optional field
	// with no value is left out.
	Attributes map[string]string
}

// The module's own reasons a reward is not paid (Technical reference 7.7,
// D-180, D-181). Each has the claim category, which no action and no
// network reason uses (D-183). A paused date is not a reason: it always
// fails the claim (ErrDistributionPaused).
const (
	// ReasonAlreadyPaid: the reward is already paid, its bit set or its
	// distribution CLOSED (CLAIM_RESULT_ALREADY_PAID).
	ReasonAlreadyPaid = "claim.already_paid"
	// claim.wallet_hold was the reason for a recipient on a wallet hold,
	// which the module no longer has (D-204). It is retired and never
	// reused.
)

// ModuleClaimReasons are the module's own reasons, in the order they are
// reported.
var ModuleClaimReasons = []string{ReasonAlreadyPaid}

// ValidateClaimReasons checks the reasons a network's claim check lists
// (Technical reference 7.7) by the reason rules (validateCheckReasons).
// Every failure wraps ErrInvalidConfig and names the reason; NewKeeper
// panics with it.
func ValidateClaimReasons(reasons []string) error {
	return validateCheckReasons("claim check", reasons)
}

// ValidateSummaryCheckReasons checks the reasons a network's summary check
// lists (D-198) by the same rules as a claim check's (validateCheckReasons).
// Every failure wraps ErrInvalidConfig and names the reason; NewKeeper
// panics with it.
func ValidateSummaryCheckReasons(reasons []string) error {
	return validateCheckReasons("summary check", reasons)
}

// IsSummaryCheckReasonName reports whether reason has the form of a
// reason a network's summary check may list (ValidateSummaryCheckReasons).
// Genesis validation, which does not know the network's list, accepts such
// a reason in a stored tally's blocked_reasons: the module's own reasons
// have no dot, so the two never meet.
func IsSummaryCheckReasonName(reason string) bool {
	return ValidateSummaryCheckReasons([]string{reason}) == nil
}

// validateCheckReasons is the reason rules of a network's claim check and
// summary check: each reason named as an action is (ValidateActionName: at
// least two dot-separated parts of lowercase letters, digits, '_' and '-'),
// at most MaxSkipReasonBytes long, so that a claim can name a claim check's
// in skip, its first part not claim, which the module's own reasons use, and
// none listed twice. what names the check in the error.
func validateCheckReasons(what string, reasons []string) error {
	seen := make(map[string]struct{}, len(reasons))
	for _, r := range reasons {
		if err := ValidateActionName(r); err != nil {
			return errorsmod.Wrapf(err, "%s reason %q", what, r)
		}
		if len(r) > MaxSkipReasonBytes {
			return ErrInvalidConfig.Wrapf("%s reason %q is %d bytes, more than %d",
				what, r, len(r), MaxSkipReasonBytes)
		}
		if r[:strings.IndexByte(r, '.')] == "claim" {
			return ErrInvalidConfig.Wrapf("%s reason %q starts with \"claim\", the module's own category", what, r)
		}
		if _, dup := seen[r]; dup {
			return ErrInvalidConfig.Wrapf("%s reason %q is listed twice", what, r)
		}
		seen[r] = struct{}{}
	}
	return nil
}

// NetworkAction is one of a network's own actions (D-182). A network's
// actions join the module's vocabulary and are granted, revoked, queried and
// checked like the module's own, module-wide, with an empty scope; a
// network's code checks one with Keeper.RequireAction or Keeper.HasAction.
type NetworkAction struct {
	// Name is the action's name: at least two dot-separated parts, each of
	// lowercase letters, digits, '_' and '-', starting with the network's
	// name, for example "example.rewards.release" (D-183).
	Name string
}

// ModuleActionCategories are the first parts the module's own action names
// and claim reasons use. A network's action may not start with one, so a
// network's action can never be mistaken for one of the module's.
// "wallet" was one until the module's wallet holds were removed (D-204): a
// network's own actions may now use it, as for its own wallet holds.
var ModuleActionCategories = []string{"distribution", "challenge", "trusted", "claim"}

// ValidateActionName checks an action name's form (D-183): at least two
// parts separated by dots, each part non-empty and made of lowercase
// letters, digits, '_' and '-'.
func ValidateActionName(name string) error {
	parts := strings.Split(name, ".")
	if len(parts) < 2 {
		return ErrInvalidConfig.Wrapf("action %q has fewer than two dot-separated parts", name)
	}
	for _, p := range parts {
		if p == "" {
			return ErrInvalidConfig.Wrapf("action %q has an empty part", name)
		}
		for _, c := range p {
			switch {
			case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
			default:
				return ErrInvalidConfig.Wrapf("action %q has the character %q: only lowercase letters, digits, '_' and '-' are allowed in a part", name, c)
			}
		}
	}
	return nil
}

// ValidateNetworkActions checks a network's own actions (D-182, D-183):
// each name well formed (ValidateActionName); its first part not one of
// ModuleActionCategories; and no name repeating the module's own actions
// or another of the network's. Every failure wraps ErrInvalidConfig and
// names the action; NewKeeper panics with it.
func ValidateNetworkActions(actions []NetworkAction) error {
	seen := make(map[string]struct{}, len(ValidActions)+len(actions))
	for _, a := range ValidActions {
		seen[a] = struct{}{}
	}
	for _, a := range actions {
		if err := ValidateActionName(a.Name); err != nil {
			return err
		}
		first := a.Name[:strings.IndexByte(a.Name, '.')]
		for _, c := range ModuleActionCategories {
			if first == c {
				return ErrInvalidConfig.Wrapf("network action %q starts with %q, a category the module uses", a.Name, c)
			}
		}
		if _, dup := seen[a.Name]; dup {
			return ErrInvalidConfig.Wrapf("network action %q repeats another action", a.Name)
		}
		seen[a.Name] = struct{}{}
	}
	return nil
}

// WithNetworkActions returns td with the network's own actions, after
// ValidateNetworkActions. They are copied.
func (td TypeDefinitions) WithNetworkActions(actions []NetworkAction) (TypeDefinitions, error) {
	if err := ValidateNetworkActions(actions); err != nil {
		return td, err
	}
	td.networkActions = append([]NetworkAction(nil), actions...)
	return td, nil
}

// ActionList returns the vocabulary for td, a fresh slice: the module's own
// actions followed by the network's, in the order its code lists them.
func (td TypeDefinitions) ActionList() []string {
	actions := append([]string(nil), ValidActions...)
	for _, a := range td.networkActions {
		actions = append(actions, a.Name)
	}
	return actions
}
