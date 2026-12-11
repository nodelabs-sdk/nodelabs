package keeper

import (
	"context"
	"fmt"
	"sort"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// License stands in for x/license's vote weights: each holder's capped
// weight and the capped total, which is the sum of the holders' weights
// unless Total is set. Reads counts the reads: the total, the settings and
// each holder's weight; SettingsReads counts the settings reads alone.
type License struct {
	Weights       map[string]uint64
	Total         *uint64
	Reads         int
	SettingsReads int
	// Released holds the released license holds, keyed by HoldKey; a hold
	// not in it reads as not released. HoldReads counts HoldReleased calls,
	// apart from Reads.
	Released  map[string]int64
	HoldReads int
}

// HoldKey is the key of a hold in License.Released.
func HoldKey(holder, licenseType string, holdDay uint32) string {
	return fmt.Sprintf("%s/%s/%d", holder, licenseType, holdDay)
}

// Release marks a hold released at height.
func (l *License) Release(holder, licenseType string, holdDay uint32, height int64) {
	if l.Released == nil {
		l.Released = map[string]int64{}
	}
	l.Released[HoldKey(holder, licenseType, holdDay)] = height
}

// HoldReleased implements types.LicenseHoldKeeper.
func (l *License) HoldReleased(_ context.Context, holder sdk.AccAddress, licenseType string, holdDay uint32) (bool, int64, error) {
	l.HoldReads++
	h, ok := l.Released[HoldKey(holder.String(), licenseType, holdDay)]
	return ok, h, nil
}

var _ types.LicenseKeeper = (*License)(nil)

// NewLicense returns weights with no holder.
func NewLicense() *License { return &License{Weights: map[string]uint64{}} }

// Set sets a holder's capped weight; 0 removes it.
func (l *License) Set(holder string, w uint64) {
	if w == 0 {
		delete(l.Weights, holder)
		return
	}
	l.Weights[holder] = w
}

// CappedVoteWeightReader implements types.LicenseKeeper: one read for the
// settings, counted in Reads and in SettingsReads, then one read per holder.
func (l *License) CappedVoteWeightReader(context.Context) (func(context.Context, string) (uint64, error), error) {
	l.Reads++
	l.SettingsReads++
	return func(_ context.Context, holder string) (uint64, error) {
		l.Reads++
		return l.Weights[holder], nil
	}, nil
}

// GetTotalCappedVoteWeight implements types.LicenseKeeper.
func (l *License) GetTotalCappedVoteWeight(context.Context) (uint64, error) {
	l.Reads++
	if l.Total != nil {
		return *l.Total, nil
	}
	var t uint64
	for _, w := range l.Weights {
		t += w
	}
	return t, nil
}

// Staking stands in for x/staking with real validator and delegation
// records. A validator's last power and the bonded pool are what the test
// sets, so tests can make them disagree with the tokens as a real chain
// does between validator-set updates. Reads counts the calls.
type Staking struct {
	Validators  map[string]stakingtypes.Validator
	Power       map[string]int64
	Delegations map[string][]stakingtypes.Delegation
	// TotalPower and Bonded override the sums of the bonded validators'
	// power and tokens when set.
	TotalPower *math.Int
	Bonded     *math.Int
	Reads      int
	// BondedWalks counts the calls of IterateBondedValidatorsByPower.
	BondedWalks int
	codec       address.Codec
}

var _ types.StakingKeeper = (*Staking)(nil)

// NewStaking returns staking with no validator.
func NewStaking() *Staking {
	return &Staking{
		Validators: map[string]stakingtypes.Validator{}, Power: map[string]int64{},
		Delegations: map[string][]stakingtypes.Delegation{},
		codec:       addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32ValidatorAddrPrefix()),
	}
}

// SetValidator sets the validator operated by operator's account: its
// tokens, delegator shares, last power and whether it is bonded. It returns
// the operator address.
func (s *Staking) SetValidator(operator sdk.AccAddress, tokens math.Int, shares math.LegacyDec, power int64, bonded bool) string {
	valoper := sdk.ValAddress(operator).String()
	status := stakingtypes.Unbonded
	if bonded {
		status = stakingtypes.Bonded
	}
	s.Validators[valoper] = stakingtypes.Validator{OperatorAddress: valoper, Tokens: tokens, DelegatorShares: shares, Status: status}
	if bonded {
		s.Power[valoper] = power
	} else {
		delete(s.Power, valoper)
	}
	return valoper
}

// Delegate adds a delegation of shares from delegator to the validator
// operated by operator. It does not change the validator's shares.
func (s *Staking) Delegate(delegator, operator sdk.AccAddress, shares math.LegacyDec) {
	s.Delegations[delegator.String()] = append(s.Delegations[delegator.String()],
		stakingtypes.NewDelegation(delegator.String(), sdk.ValAddress(operator).String(), shares))
}

// GetLastValidatorPower implements types.StakingKeeper.
func (s *Staking) GetLastValidatorPower(_ context.Context, operator sdk.ValAddress) (int64, error) {
	s.Reads++
	return s.Power[operator.String()], nil
}

// GetLastTotalPower implements types.StakingKeeper.
func (s *Staking) GetLastTotalPower(context.Context) (math.Int, error) {
	s.Reads++
	if s.TotalPower != nil {
		return *s.TotalPower, nil
	}
	var t int64
	for _, p := range s.Power {
		t += p
	}
	return math.NewInt(t), nil
}

// ValidatorAddressCodec implements types.StakingKeeper.
func (s *Staking) ValidatorAddressCodec() address.Codec { return s.codec }

// IterateBondedValidatorsByPower implements types.StakingKeeper.
func (s *Staking) IterateBondedValidatorsByPower(_ context.Context, fn func(int64, stakingtypes.ValidatorI) bool) error {
	s.Reads++
	s.BondedWalks++
	var bonded []stakingtypes.Validator
	for _, v := range s.Validators {
		if v.IsBonded() {
			bonded = append(bonded, v)
		}
	}
	sort.Slice(bonded, func(i, j int) bool {
		pi, pj := s.Power[bonded[i].OperatorAddress], s.Power[bonded[j].OperatorAddress]
		if pi != pj {
			return pi > pj
		}
		return bonded[i].OperatorAddress < bonded[j].OperatorAddress
	})
	for i, v := range bonded {
		if fn(int64(i), v) {
			break
		}
	}
	return nil
}

// GetValidator implements types.StakingKeeper.
func (s *Staking) GetValidator(_ context.Context, addr sdk.ValAddress) (stakingtypes.Validator, error) {
	s.Reads++
	v, ok := s.Validators[addr.String()]
	if !ok {
		return v, stakingtypes.ErrNoValidatorFound
	}
	return v, nil
}

// IterateDelegations implements types.StakingKeeper.
func (s *Staking) IterateDelegations(_ context.Context, delegator sdk.AccAddress, fn func(int64, stakingtypes.DelegationI) bool) error {
	s.Reads++
	for i, d := range s.Delegations[delegator.String()] {
		if fn(int64(i), d) {
			break
		}
	}
	return nil
}

// TotalBondedTokens implements types.StakingKeeper.
func (s *Staking) TotalBondedTokens(context.Context) (math.Int, error) {
	s.Reads++
	if s.Bonded != nil {
		return *s.Bonded, nil
	}
	t := math.ZeroInt()
	for _, v := range s.Validators {
		if v.IsBonded() {
			t = t.Add(v.Tokens)
		}
	}
	return t, nil
}
