package keeper

import (
	"context"
	"sort"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestLicenseType is the license type TestConfig weighs, at weight 1 and
// with no per-holder cap, so a holder's weight is its count of it.
const TestLicenseType = "node"

// License stands in for x/license's counts (D-179): each holder's active
// count per license type, and the license types x/license has. Reads counts
// CurrentCount calls, Walks counts IterateActiveCounts calls and TypeReads
// counts HasLicenseType calls. Err, when set, is returned by every call.
type License struct {
	Counts    map[string]map[string]uint64
	Types     map[string]bool
	Reads     int
	Walks     int
	TypeReads int
	Err       error
	// Walk, when not nil, is what IterateActiveCounts passes, in this order,
	// in place of Counts, so a test can pass holders out of the order
	// x/license keeps. CurrentCount still reads Counts.
	Walk []ActiveCount
}

// ActiveCount is one entry IterateActiveCounts passes: a holder's active
// count of a license type.
type ActiveCount struct {
	Holder      string
	LicenseType string
	Count       uint64
}

var _ types.LicenseKeeper = (*License)(nil)

// NewLicense returns counts with no holder, knowing TestLicenseType.
func NewLicense() *License {
	return &License{Counts: map[string]map[string]uint64{}, Types: map[string]bool{TestLicenseType: true}}
}

// Set sets a holder's count of TestLicenseType, which under TestConfig is
// its weight; 0 removes it.
func (l *License) Set(holder string, w uint64) { l.SetCount(holder, TestLicenseType, w) }

// SetCount sets a holder's active count of a license type; 0 removes it.
// The type becomes one x/license has.
func (l *License) SetCount(holder, licenseType string, n uint64) {
	l.Types[licenseType] = true
	if n == 0 {
		delete(l.Counts[holder], licenseType)
		if len(l.Counts[holder]) == 0 {
			delete(l.Counts, holder)
		}
		return
	}
	if l.Counts[holder] == nil {
		l.Counts[holder] = map[string]uint64{}
	}
	l.Counts[holder][licenseType] = n
}

// CurrentCount implements types.LicenseKeeper.
func (l *License) CurrentCount(_ context.Context, holder, licenseType string) (uint64, error) {
	l.Reads++
	if l.Err != nil {
		return 0, l.Err
	}
	return l.Counts[holder][licenseType], nil
}

// IterateActiveCounts implements types.LicenseKeeper: holders in ascending
// order of their address strings, as x/license's string keys sort them, and
// each holder's types in ascending order; or Walk as it is, when set.
func (l *License) IterateActiveCounts(_ context.Context, fn func(holder, licenseType string, count uint64) bool) error {
	l.Walks++
	if l.Err != nil {
		return l.Err
	}
	if l.Walk != nil {
		for _, c := range l.Walk {
			if fn(c.Holder, c.LicenseType, c.Count) {
				return nil
			}
		}
		return nil
	}
	holders := make([]string, 0, len(l.Counts))
	for h := range l.Counts {
		holders = append(holders, h)
	}
	sort.Strings(holders)
	for _, h := range holders {
		byType := l.Counts[h]
		ts := make([]string, 0, len(byType))
		for t := range byType {
			ts = append(ts, t)
		}
		sort.Strings(ts)
		for _, t := range ts {
			if fn(h, t, byType[t]) {
				return nil
			}
		}
	}
	return nil
}

// HasLicenseType implements types.LicenseKeeper.
func (l *License) HasLicenseType(_ context.Context, id string) (bool, error) {
	l.TypeReads++
	if l.Err != nil {
		return false, l.Err
	}
	return l.Types[id], nil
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
