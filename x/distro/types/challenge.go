package types

import (
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
)

// Ceilings on stored challenge text: the largest value each config limit
// may take (Technical reference 5.2). A stored record is bounded by them, not
// by the configured value, which a later software upgrade may lower, so an
// export always imports.
const (
	MaxChallengeSummaryBytesCeiling = 4096
	MaxEvidenceSummaryBytesCeiling  = 4096
	MaxURIBytesCeiling              = 2048
	MaxEvidenceEntriesCeiling       = 50
)

// IsChallengeable reports whether a distribution in status s can be
// challenged: VOTING, APPROVED or STALE, from when voting opens until
// finalization (D-45, D-47). A challenge period can be extended only on an
// APPROVED date (MsgExtendChallengePeriod).
func IsChallengeable(s DistributionStatus) bool {
	return s == StatusVoting || s == StatusApproved || s == StatusStale
}

// IsUnresolved reports whether a challenge is OPEN or UNDER_REVIEW: its bond
// is held and it holds back its date's finalization (D-49).
func IsUnresolved(s ChallengeStatus) bool {
	return s == ChallengeOpen || s == ChallengeUnderReview
}

// IsResolved reports whether a challenge has been ruled on.
func IsResolved(s ChallengeStatus) bool {
	return s == ChallengeUpheld || s == ChallengeRejected || s == ChallengeClosed
}

// The text rule, for every free-text field of the challenge messages and
// records (a summary, a reason; not an evidence link, which has its own
// rule), applied alike by ValidateBasic (CheckText), the handlers and genesis
// validation (ValidateText):
//
//   - valid UTF-8;
//   - no control character (Unicode category Cc) except line feed, U+000A;
//   - none of the bidirectional embedding, override and isolate controls,
//     U+202A to U+202E and U+2066 to U+2069;
//   - a required field has at least one character that is graphic and not
//     white space (unicode.IsGraphic and not unicode.IsSpace), so white
//     space or zero-width characters alone are not enough;
//   - an optional field is empty or has such a character, for the same
//     reason.
//
// Lengths are limited in bytes of the UTF-8 encoding, not characters.

// ValidateText checks free text against the text rule and a limit of max
// bytes. A character the rule refuses fails with ErrInvalidText, naming the
// field and the code point; any other failure with registered, the error
// of the message or record that carried the text.
func ValidateText(name, s string, max uint32, required bool, registered *errorsmod.Error) error {
	if uint32(len(s)) > max {
		return registered.Wrapf("%s is %d bytes, more than %d", name, len(s), max)
	}
	return CheckText(name, s, required, registered)
}

// CheckText is ValidateText without the length limit, which needs the
// config: what ValidateBasic checks.
func CheckText(name, s string, required bool, registered *errorsmod.Error) error {
	if !utf8.ValidString(s) {
		return registered.Wrapf("%s is not UTF-8 text", name)
	}
	visible := false
	for _, r := range s {
		if forbiddenInText(r) {
			return ErrInvalidText.Wrapf("%s has the character %U: free text may not hold a control character other than line feed (U+000A), "+
				"nor a bidirectional embedding, override or isolate control (U+202A to U+202E, U+2066 to U+2069)", name, r)
		}
		if !visible && unicode.IsGraphic(r) && !unicode.IsSpace(r) {
			visible = true
		}
	}
	if visible {
		return nil
	}
	if required {
		return registered.Wrapf("%s is required: it has no visible character", name)
	}
	if s != "" {
		return registered.Wrapf("%s has no visible character: leave it empty or say something", name)
	}
	return nil
}

// forbiddenInText reports whether the text rule refuses r.
func forbiddenInText(r rune) bool {
	switch {
	case r == '\n':
		return false
	case unicode.Is(unicode.Cc, r):
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// ValidateReason checks a reason against limits.max_reason_bytes (the max
// given) and the text rule. It fails with ErrInvalidReason, or
// ErrInvalidText for a character the rule refuses.
func ValidateReason(reason string, max uint32, required bool) error {
	return ValidateText("reason", reason, max, required, ErrInvalidReason)
}

// ValidateResolution checks a ruling's optional explanation (D-126): the
// summary against maxSummary bytes (limits.max_reason_bytes) and the text
// rule, the URI as an evidence link of at most maxURI bytes
// (limits.max_uri_bytes). Either, both or neither may be given. It fails
// with ErrInvalidResolution, or ErrInvalidText for a character the text
// rule refuses.
func ValidateResolution(summary, uri string, maxSummary, maxURI uint32) error {
	if err := ValidateText("resolution_summary", summary, maxSummary, false, ErrInvalidResolution); err != nil {
		return err
	}
	if err := validateURI("resolution_uri", uri, maxURI); err != nil {
		return ErrInvalidResolution.Wrap(err.Error())
	}
	return nil
}

// ValidateEvidenceURI checks an optional evidence link: empty, or ipfs://
// followed by a valid CID and optionally a path, of at most max bytes. It
// returns a plain error the caller wraps.
func ValidateEvidenceURI(uri string, max uint32) error {
	return validateURI("uri", uri, max)
}

// validateURI is ValidateEvidenceURI for the field named.
func validateURI(name, uri string, max uint32) error {
	if uri == "" {
		return nil
	}
	if uint32(len(uri)) > max {
		return fmt.Errorf("%s is %d bytes, more than %d", name, len(uri), max)
	}
	const scheme = "ipfs://"
	if !strings.HasPrefix(uri, scheme) {
		return fmt.Errorf("%s must start with %s", name, scheme)
	}
	rest := uri[len(scheme):]
	cid, path, _ := strings.Cut(rest, "/")
	if err := ValidateCID(cid); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, r := range path {
		if !isPathChar(r) {
			return fmt.Errorf("%s: path has the character %q", name, r)
		}
	}
	return nil
}

// isPathChar reports whether r may appear in a URI path: RFC 3986's
// unreserved and sub-delimiter characters, ':', '@', '%' and '/'.
func isPathChar(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("-._~!$&'()*+,;=:@%/", r)
}

// ValidateCID checks an IPFS content identifier: a version 0 CID (the
// base58btc encoding of a 34-byte SHA2-256 multihash, starting "Qm"), or a
// version 1 CID in base32 (multibase prefix 'b', lower case, no padding) or
// base58btc (prefix 'z'), whose bytes are version 1, a content codec and a
// multihash whose digest has the length it states.
func ValidateCID(cid string) error {
	switch {
	case len(cid) == 46 && strings.HasPrefix(cid, "Qm"):
		b, err := decodeBase58(cid)
		if err != nil {
			return err
		}
		if len(b) != 34 || b[0] != 0x12 || b[1] != 0x20 {
			return fmt.Errorf("CID %q is not a SHA2-256 multihash", cid)
		}
		return nil
	case strings.HasPrefix(cid, "b"):
		body := cid[1:]
		if body == "" || strings.ToLower(body) != body {
			return fmt.Errorf("CID %q is not lower-case base32", cid)
		}
		b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(body))
		if err != nil {
			return fmt.Errorf("CID %q is not base32: %v", cid, err)
		}
		return checkCIDv1(cid, b)
	case strings.HasPrefix(cid, "z"):
		b, err := decodeBase58(cid[1:])
		if err != nil {
			return err
		}
		return checkCIDv1(cid, b)
	}
	return fmt.Errorf("%q is not a CID", cid)
}

// checkCIDv1 checks a version 1 CID's bytes: the version, a codec and a
// multihash, with nothing after the digest.
func checkCIDv1(cid string, b []byte) error {
	version, b, ok := uvarint(b)
	if !ok || version != 1 {
		return fmt.Errorf("CID %q is not version 1", cid)
	}
	if _, b, ok = uvarint(b); !ok {
		return fmt.Errorf("CID %q has no codec", cid)
	}
	if _, b, ok = uvarint(b); !ok {
		return fmt.Errorf("CID %q has no multihash", cid)
	}
	n, b, ok := uvarint(b)
	if !ok || n == 0 || uint64(len(b)) != n {
		return fmt.Errorf("CID %q has a multihash of the wrong length", cid)
	}
	return nil
}

// uvarint reads an unsigned varint of at most 9 bytes, as multiformats
// limits it, and returns the bytes after it.
func uvarint(b []byte) (uint64, []byte, bool) {
	v, n := binary.Uvarint(b)
	if n <= 0 || n > 9 {
		return 0, nil, false
	}
	return v, b[n:], true
}

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// decodeBase58 decodes Bitcoin-alphabet base58, keeping leading zeros.
func decodeBase58(s string) ([]byte, error) {
	if s == "" {
		return nil, fmt.Errorf("empty base58 text")
	}
	n := new(big.Int)
	radix := big.NewInt(58)
	zeros := 0
	for i, r := range s {
		d := strings.IndexRune(base58Alphabet, r)
		if d < 0 {
			return nil, fmt.Errorf("%q is not base58", s)
		}
		if d == 0 && i == zeros {
			zeros++
		}
		n.Mul(n, radix)
		n.Add(n, big.NewInt(int64(d)))
	}
	return append(make([]byte, zeros), n.Bytes()...), nil
}

// SlashAmount is the part of a bond a ruling slashes: the bond times the
// fraction, truncated to a whole number, so the challenger never gets back
// less than the fraction leaves it.
func SlashAmount(bond math.Int, fraction math.LegacyDec) math.Int {
	if fraction.IsNil() || !fraction.IsPositive() {
		return math.ZeroInt()
	}
	return fraction.MulInt(bond).TruncateInt()
}

// RequireSlashFraction checks a rejection's slash fraction: required, so
// that one left out never returns the whole bond by mistake (a ruling
// can't be changed, D-56), and from 0 to 1 (D-54); else
// ErrInvalidSlashFraction.
func RequireSlashFraction(f math.LegacyDec) error {
	if f.IsNil() {
		return ErrInvalidSlashFraction.Wrap("slash_fraction is required: give the share of the bond to slash, from 0 to 1; 0 slashes nothing")
	}
	if f.IsNegative() || f.GT(math.LegacyOneDec()) {
		return ErrInvalidSlashFraction.Wrapf("slash_fraction %s is outside 0 to 1", f)
	}
	return nil
}

// ValidateRulingRemaining checks a rejection's or a close's
// min_challenge_period_remaining, when given (D-51, D-52): at least
// extensions.challenge.min, and at most extensions.challenge.max on an
// APPROVED date, or finalization.challenge_period, as set now, on a VOTING
// or STALE one, since approval starts a full challenge period; else
// ErrInvalidDuration, whose text gives the limit that applied. A ruling
// that gives no time passes in every status.
func ValidateRulingRemaining(remaining *time.Duration, status DistributionStatus, r ExtensionRange, challengePeriod time.Duration) error {
	if remaining == nil {
		return nil
	}
	d := *remaining
	if d < r.Min {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s is less than extensions.challenge.min %s", d, r.Min)
	}
	if status == StatusApproved {
		if d > r.Max {
			return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s is more than extensions.challenge.max %s, the most on an APPROVED distribution", d, r.Max)
		}
		return nil
	}
	if d > challengePeriod {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s is more than finalization.challenge_period %s, the most on a %s distribution, since approval starts a full challenge period",
			d, challengePeriod, status.ShortName())
	}
	return nil
}

// ValidateExtension checks an extension's min_challenge_period_remaining
// against extensions.challenge (D-50): above 0 and at most its max; else
// ErrInvalidDuration, whose text gives the limit.
func ValidateExtension(d time.Duration, r ExtensionRange) error {
	if d <= 0 {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s must be above 0", d)
	}
	if d > r.Max {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s is more than extensions.challenge.max %s", d, r.Max)
	}
	return nil
}

// validateChallengeRecords checks the challenges and their supports on their
// own and against the distributions they name (Technical reference 12, 13):
// unique ids from 1 to challenge_seq; each on a distribution in the genesis,
// in a round it has opened, filed no earlier than that round opened (by
// time: heights are not compared, since a chain restarted from an export
// starts again at a lower height); a canonical challenger; a summary within
// MaxChallengeSummaryBytesCeiling and the text rule (D-141); evidence that
// may be empty, of at most MaxEvidenceEntriesCeiling entries, each within
// the ceilings and the text rule and added no earlier than the filing and
// the entry before it; a positive bond; review and ruling
// fields set exactly as its status says; an OPEN or UNDER_REVIEW one only on
// a date that can still be challenged, and each date's open_challenge_count equal
// to its OPEN and UNDER_REVIEW challenges; and the bonds of the OPEN and
// UNDER_REVIEW challenges summing, denomination by denomination, to at most
// 2^256 - 1, the most a coin amount holds, since InitGenesis adds them up to
// check the bond account, distro_bonds, holds them. Each support names a challenge,
// once per supporter, from a canonical address with some weight, recorded no
// earlier than the challenge was filed and, once it was reviewed, no later.
//
// It accepts some states the handlers cannot produce, each harmless:
//
//   - an OPEN or UNDER_REVIEW challenge whose challenger the bank module
//     blocks (a module account). Filing refuses such a challenger, since the
//     bond could not be returned to it; but a ruling can still settle the
//     challenge: a rejection with slash_fraction 1 sends the challenger
//     nothing. Any other ruling, an uphold or close included, fails on the
//     bank module's refusal and leaves the challenge as it was. Its date is
//     held back meanwhile, as by any open challenge.
//   - gaps in the challenge ids, and a challenge_seq above the highest id.
//     Ids are only looked up, never counted or walked as a run; the next
//     filing takes challenge_seq + 1, which no challenge has.
//   - a challenge_period_end_time far in the future. It only holds back its date's finalization, and the dates
//     after it, as a long extension would; nothing reads it as a duration or
//     adds to it beyond extensions.challenge.max from the block's time.
func (gs GenesisState) validateChallengeRecords(rounds map[roundKey]DistributionRound) error {
	type distKey struct {
		typ string
		day uint32
	}
	dists := make(map[distKey]Distribution, len(gs.Distributions))
	for _, d := range gs.Distributions {
		dists[distKey{d.DistributionType, d.Day}] = d
	}
	open := map[distKey]uint64{}
	bonds := map[string]*big.Int{}
	byID := make(map[uint64]Challenge, len(gs.Challenges))
	for _, c := range gs.Challenges {
		if c.Id == 0 || c.Id > gs.ChallengeSeq {
			return fmt.Errorf("challenge %d: ids run from 1 to challenge_seq %d", c.Id, gs.ChallengeSeq)
		}
		if _, dup := byID[c.Id]; dup {
			return fmt.Errorf("challenge %d listed twice", c.Id)
		}
		byID[c.Id] = c
		d, ok := dists[distKey{c.DistributionType, c.Day}]
		if !ok {
			return fmt.Errorf("challenge %d: no distribution %s %s", c.Id, c.DistributionType, DateFromDay(c.Day))
		}
		r, ok := rounds[roundKey{c.DistributionType, c.Day, c.Round}]
		if !ok {
			return fmt.Errorf("challenge %d: filed in round %d of %s %s, which has no round record", c.Id, c.Round,
				c.DistributionType, DateFromDay(c.Day))
		}
		if c.FiledTime.Before(r.OpenedTime) {
			return fmt.Errorf("challenge %d: filed at %s, before its round %d opened at %s", c.Id,
				c.FiledTime.UTC().Format(time.RFC3339Nano), c.Round, r.OpenedTime.UTC().Format(time.RFC3339Nano))
		}
		if err := validateChallenge(c, d); err != nil {
			return fmt.Errorf("challenge %d: %w", c.Id, err)
		}
		if IsUnresolved(c.Status) {
			open[distKey{c.DistributionType, c.Day}]++
			sum, ok := bonds[c.Bond.Denom]
			if !ok {
				sum = new(big.Int)
				bonds[c.Bond.Denom] = sum
			}
			if sum.Add(sum, c.Bond.Amount.BigInt()).BitLen() > math.MaxBitLen {
				return fmt.Errorf("challenge %d: the bonds of the OPEN and UNDER_REVIEW challenges in %s add up to more than 2^%d - 1",
					c.Id, c.Bond.Denom, math.MaxBitLen)
			}
		}
	}
	// In genesis order, not the map's, so the error names the same date
	// every time.
	for _, d := range gs.Distributions {
		if n := open[distKey{d.DistributionType, d.Day}]; d.OpenChallengeCount != n {
			return fmt.Errorf("distribution %s %s has open_challenge_count %d, but %d of its challenges are OPEN or UNDER_REVIEW",
				d.DistributionType, DateFromDay(d.Day), d.OpenChallengeCount, n)
		}
	}
	type supportKey struct {
		id        uint64
		supporter string
	}
	seen := make(map[supportKey]struct{}, len(gs.ChallengeSupporters))
	for _, s := range gs.ChallengeSupporters {
		c, ok := byID[s.ChallengeId]
		if !ok {
			return fmt.Errorf("support of challenge %d by %s: no such challenge", s.ChallengeId, s.Address)
		}
		if _, dup := seen[supportKey{s.ChallengeId, s.Address}]; dup {
			return fmt.Errorf("support of challenge %d by %s listed twice", s.ChallengeId, s.Address)
		}
		seen[supportKey{s.ChallengeId, s.Address}] = struct{}{}
		if err := validateSupport(s, c); err != nil {
			return fmt.Errorf("support of challenge %d by %s: %w", s.ChallengeId, s.Address, err)
		}
	}
	return nil
}

// validateChallenge checks one challenge with the distribution it names.
func validateChallenge(c Challenge, d Distribution) error {
	if err := ValidateAddress("challenger", c.Challenger); err != nil {
		return err
	}
	if c.Round == 0 || c.Round > d.Round {
		return fmt.Errorf("round %d: the distribution is in round %d", c.Round, d.Round)
	}
	if err := ValidateText("summary", c.Summary, MaxChallengeSummaryBytesCeiling, true, ErrInvalidChallenge); err != nil {
		return err
	}
	if c.FiledHeight < 1 || c.FiledTime.IsZero() {
		return fmt.Errorf("filed_height and filed_time must be set")
	}
	if len(c.Evidence) > MaxEvidenceEntriesCeiling {
		return fmt.Errorf("%d evidence entries, more than %d", len(c.Evidence), MaxEvidenceEntriesCeiling)
	}
	for i, e := range c.Evidence {
		if err := ValidateText("summary", e.Summary, MaxEvidenceSummaryBytesCeiling, true, ErrInvalidEvidence); err != nil {
			return fmt.Errorf("evidence entry %d: %w", i, err)
		}
		if err := ValidateEvidenceURI(e.Uri, MaxURIBytesCeiling); err != nil {
			return fmt.Errorf("evidence entry %d: %w", i, err)
		}
		if e.Height < 1 || e.Time.IsZero() {
			return fmt.Errorf("evidence entry %d has no height or time", i)
		}
		if e.Time.Before(c.FiledTime) {
			return fmt.Errorf("evidence entry %d was added before the challenge was filed", i)
		}
		if i > 0 && e.Time.Before(c.Evidence[i-1].Time) {
			return fmt.Errorf("evidence entry %d was added before entry %d", i, i-1)
		}
	}
	if err := c.Bond.Validate(); err != nil || !c.Bond.IsPositive() {
		return fmt.Errorf("bond %q must be a positive coin", c.Bond)
	}
	if err := c.ValidateTimes(); err != nil {
		return err
	}
	if IsUnresolved(c.Status) && c.SlashedAmount != nil {
		return fmt.Errorf("an %s challenge has no slashed_amount until it is resolved", c.Status.ShortName())
	}
	reviewed := c.ReviewedHeight != 0 || c.ReviewedTime != nil
	resolved := c.ResolvedHeight != 0 || c.ResolvedTime != nil || c.ResolutionSummary != "" || c.ResolutionUri != "" || c.SlashedAmount != nil
	switch c.Status {
	case ChallengeOpen:
		if reviewed || resolved {
			return fmt.Errorf("an OPEN challenge has no review or ruling")
		}
	case ChallengeUnderReview:
		if resolved {
			return fmt.Errorf("a challenge UNDER_REVIEW has no ruling")
		}
	case ChallengeUpheld, ChallengeRejected, ChallengeClosed:
	default:
		return fmt.Errorf("status %s is not a challenge status", c.Status.ShortName())
	}
	if c.Status != ChallengeOpen {
		if c.ReviewedHeight < 1 || c.ReviewedTime == nil || c.ReviewedTime.Before(c.FiledTime) {
			return fmt.Errorf("a %s challenge was reviewed, at a height of at least 1, no earlier than it was filed", c.Status.ShortName())
		}
		if n := len(c.Evidence); n > 0 {
			if last := c.Evidence[n-1].Time; TimeBefore(c.ReviewedTime, &last) {
				return fmt.Errorf("evidence was added after the challenge was reviewed")
			}
		}
	}
	if IsResolved(c.Status) {
		if c.ResolvedHeight < 1 || c.ResolvedTime == nil || TimeBefore(c.ResolvedTime, c.ReviewedTime) {
			return fmt.Errorf("a %s challenge was ruled on, at a height of at least 1, no earlier than its review", c.Status.ShortName())
		}
		if err := ValidateResolution(c.ResolutionSummary, c.ResolutionUri, MaxReasonBytesCeiling, MaxURIBytesCeiling); err != nil {
			return err
		}
		if err := validateSlashedAmount(c); err != nil {
			return err
		}
	}
	if IsUnresolved(c.Status) && !IsChallengeable(d.Status) {
		return fmt.Errorf("an %s challenge on a %s distribution: only a VOTING, APPROVED or STALE one can be challenged, and an open challenge holds back finalization",
			c.Status.ShortName(), d.Status.ShortName())
	}
	// An open challenge holds back a reset (D-140), so it is in the current
	// round.
	if IsUnresolved(c.Status) && c.Round != d.Round {
		return fmt.Errorf("an %s challenge in round %d, but the distribution is in round %d: a reset needs every challenge ruled on",
			c.Status.ShortName(), c.Round, d.Round)
	}
	// An uphold makes its date STALE, and only a reset, which ends the round,
	// moves it on (D-32, D-116).
	if c.Status == ChallengeUpheld && c.Round == d.Round && d.Status != StatusStale && d.Status != StatusWaiting {
		return fmt.Errorf("an UPHELD challenge in the current round %d of a %s distribution: an uphold makes its date STALE until a reset",
			c.Round, d.Status.ShortName())
	}
	return nil
}

// validateSlashedAmount checks a resolved challenge's slashed_amount: in
// the bond's coin, from 0 to the bond, and 0 if it was upheld or closed:
// only a rejection slashes (D-53, D-54).
func validateSlashedAmount(c Challenge) error {
	s := c.SlashedAmount
	if s == nil {
		return fmt.Errorf("a %s challenge has a slashed_amount, 0 if nothing was slashed", c.Status.ShortName())
	}
	if s.Denom != c.Bond.Denom || s.Amount.IsNil() {
		return fmt.Errorf("slashed_amount %s is not in the bond's coin %s", s, c.Bond.Denom)
	}
	if s.Amount.IsNegative() || s.Amount.GT(c.Bond.Amount) {
		return fmt.Errorf("slashed_amount %s is not from 0 to the bond %s", s, c.Bond)
	}
	if c.Status != ChallengeRejected && !s.Amount.IsZero() {
		return fmt.Errorf("a %s challenge slashed nothing, since only a rejection slashes: its slashed_amount is 0, not %s", c.Status.ShortName(), s)
	}
	return nil
}

// validateSupport checks one support record with its challenge. The
// challenger need not have one: they can withdraw it (D-225).
func validateSupport(s ChallengeSupporter, c Challenge) error {
	if err := ValidateAddress("address", s.Address); err != nil {
		return err
	}
	if s.SupportedHeight < 1 || s.SupportedTime.Before(c.FiledTime) {
		return fmt.Errorf("recorded at a height of at least 1, no earlier than the challenge was filed")
	}
	if c.Status != ChallengeOpen && TimeBefore(c.ReviewedTime, &s.SupportedTime) {
		return fmt.Errorf("recorded after the challenge was reviewed")
	}
	return nil
}
