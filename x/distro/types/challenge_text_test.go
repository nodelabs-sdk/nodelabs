package types_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The text rule at each boundary: line feed is the only control character
// allowed; the bidirectional embedding, override and isolate controls are
// refused, the characters either side of their ranges are not; a required
// field needs a visible character, so white space or zero-width characters
// alone fail, and an optional field is empty or has one. A refused character fails with ErrInvalidText naming the
// field and the code point; the rest with the field's own error.
func TestTextRule(t *testing.T) {
	refused := map[string]string{
		"\x00": "U+0000", "\x1b": "U+001B", "\r": "U+000D", "\t": "U+0009", "\x1f": "U+001F", "\x7f": "U+007F",
		"\u0080": "U+0080", "\u009f": "U+009F",
		"\u202a": "U+202A", "\u202b": "U+202B", "\u202c": "U+202C", "\u202d": "U+202D", "\u202e": "U+202E",
		"\u2066": "U+2066", "\u2067": "U+2067", "\u2068": "U+2068", "\u2069": "U+2069",
	}
	for ch, cp := range refused {
		err := types.CheckText("summary", "a"+ch+"b", true, types.ErrInvalidChallenge)
		require.ErrorIs(t, err, types.ErrInvalidText, cp)
		require.ErrorContains(t, err, "summary has the character "+cp, cp)
		err = types.ValidateResolution("ok"+ch, "", 100, 100)
		require.ErrorIs(t, err, types.ErrInvalidText, cp)
		require.ErrorContains(t, err, "resolution_summary has the character "+cp, cp)
	}
	for _, ok := range []string{
		"line one\nline two", "\u00a0x", "\u2029x", "\u202fx", "\u2065x", "\u206ax", "x\u200b", "\u00e9", "\U0001F600",
	} {
		require.NoError(t, types.CheckText("summary", ok, true, types.ErrInvalidChallenge), "%q", ok)
	}
	// Required: white space and zero-width characters alone are not enough.
	for _, blank := range []string{"", " ", "\n", " \n ", "\u200b", "\u200b\u200c\u200d\u2060\ufeff", "\u00a0", "\u3000"} {
		require.ErrorIs(t, types.CheckText("summary", blank, true, types.ErrInvalidChallenge), types.ErrInvalidChallenge, "%q", blank)
		// Optional: empty is fine, and text with nothing visible is not.
		err := types.CheckText("resolution_summary", blank, false, types.ErrInvalidResolution)
		if blank == "" {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, types.ErrInvalidResolution, "optional %q", blank)
			require.ErrorContains(t, err, "no visible character", "optional %q", blank)
		}
	}
	require.ErrorIs(t, types.CheckText("summary", "\xff", false, types.ErrInvalidEvidence), types.ErrInvalidEvidence)

	// Lengths count bytes: two-byte characters reach the limit at half as
	// many characters.
	require.NoError(t, types.ValidateText("summary", strings.Repeat("\u00e9", 50), 100, true, types.ErrInvalidChallenge))
	require.ErrorIs(t, types.ValidateText("summary", strings.Repeat("\u00e9", 50)+"a", 100, true, types.ErrInvalidChallenge), types.ErrInvalidChallenge)
}

// Every challenge message applies the text rule to its summary or reason
// in ValidateBasic: a text of one zero-width space is refused, a summary
// with a line feed is accepted, and one with a carriage return, NUL, ESC or
// U+202E is refused. Evidence has the same rule at filing as when added.
func TestChallengeMessagesTextRule(t *testing.T) {
	addr := sample.AccAddress()
	file := func(s string) error {
		return (&types.MsgFileChallenge{Challenger: addr, DistributionType: "network", Date: "2026-11-02", Summary: s}).ValidateBasic()
	}
	fileEvidence := func(s string) error {
		return (&types.MsgFileChallenge{Challenger: addr, DistributionType: "network", Date: "2026-11-02", Summary: "s",
			Evidence: &types.EvidenceInput{Summary: s}}).ValidateBasic()
	}
	add := func(s string) error {
		return (&types.MsgAddChallengeEvidence{Challenger: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", Evidence: &types.EvidenceInput{Summary: s}}).ValidateBasic()
	}
	rulings := map[string]func(string) error{
		"uphold": func(r string) error {
			return (&types.MsgUpholdChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: r}).ValidateBasic()
		},
		"reject": func(r string) error {
			return (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: r, SlashFraction: math.LegacyZeroDec()}).ValidateBasic()
		},
		"close": func(r string) error {
			return (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: r}).ValidateBasic()
		},
	}

	require.NoError(t, file("node X is paid twice\nsee the tree"))
	require.NoError(t, add("node X is paid twice\nsee the tree"))
	require.NoError(t, fileEvidence("node X is paid twice\nsee the tree"))
	require.ErrorIs(t, file("\u200b"), types.ErrInvalidChallenge)
	require.ErrorIs(t, add("\u200b"), types.ErrInvalidEvidence)
	require.ErrorIs(t, fileEvidence("\u200b"), types.ErrInvalidEvidence)
	require.ErrorIs(t, fileEvidence(""), types.ErrInvalidEvidence)
	for _, bad := range []string{"a\rb", "a\x00b", "a\x1bb", "a\u202eb"} {
		require.ErrorIs(t, file(bad), types.ErrInvalidText, "%q", bad)
		require.ErrorIs(t, add(bad), types.ErrInvalidText, "%q", bad)
		require.ErrorIs(t, fileEvidence(bad), types.ErrInvalidText, "%q", bad)
		for name, rule := range rulings {
			require.ErrorIs(t, rule(bad), types.ErrInvalidText, "%s %q", name, bad)
		}
	}
	for name, rule := range rulings {
		require.NoError(t, rule(""), name+": a resolution summary is optional")
		require.ErrorIs(t, rule("\u200b"), types.ErrInvalidResolution, name)
		require.NoError(t, rule("checked\nfine"), name)
	}
}

// A negative min_challenge_period_remaining is refused before it reaches
// the chain, on a ruling and on an extension. Zero passes ValidateBasic on
// a ruling: the handler checks it against extensions.challenge.min.
func TestNegativeMinChallengePeriodRemainingRefused(t *testing.T) {
	addr := sample.AccAddress()
	neg, zero := -time.Second, time.Duration(0)
	require.ErrorIs(t, (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec(),
		MinChallengePeriodRemaining: &neg}).ValidateBasic(), types.ErrInvalidDuration)
	require.ErrorIs(t, (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: "r",
		MinChallengePeriodRemaining: &neg}).ValidateBasic(), types.ErrInvalidDuration)
	require.NoError(t, (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec(),
		MinChallengePeriodRemaining: &zero}).ValidateBasic())
	require.NoError(t, (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: "r"}).ValidateBasic())
	require.ErrorIs(t, (&types.MsgExtendChallengePeriod{Signer: addr, DistributionType: "network", Date: "2026-11-02",
		MinChallengePeriodRemaining: neg}).ValidateBasic(), types.ErrInvalidDuration)
	require.ErrorIs(t, (&types.MsgExtendChallengePeriod{Signer: addr, DistributionType: "network", Date: "2026-11-02"}).ValidateBasic(),
		types.ErrInvalidDuration, "an extension's time is required")
	require.NoError(t, (&types.MsgExtendChallengePeriod{Signer: addr, DistributionType: "network", Date: "2026-11-02",
		MinChallengePeriodRemaining: time.Hour}).ValidateBasic(), "an extension takes no reason")
}

// ValidateExtension on its own, without ValidateBasic in front: an
// extension's time is above 0 and at most extensions.challenge.max, so a
// negative value and 0 fail, 1ns and exactly the max pass, and 1ns more
// than the max fails, each with ErrInvalidDuration.
func TestValidateExtensionBounds(t *testing.T) {
	r := types.ExtensionRange{Min: 6 * time.Hour, Max: 30 * types.Day}
	for _, bad := range []time.Duration{-time.Nanosecond, 0, r.Max + time.Nanosecond} {
		require.ErrorIs(t, types.ValidateExtension(bad, r), types.ErrInvalidDuration, bad)
	}
	for _, ok := range []time.Duration{time.Nanosecond, r.Max} {
		require.NoError(t, types.ValidateExtension(ok, r), ok)
	}
}

// A rejection's slash_fraction is required: one left out or empty fails
// ValidateBasic with ErrInvalidSlashFraction, whose text says 0 slashes
// nothing; 0 and 1 pass, and anything outside 0 to 1 fails.
func TestRejectionNeedsSlashFraction(t *testing.T) {
	addr := sample.AccAddress()
	reject := func(f math.LegacyDec) error {
		return (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", SlashFraction: f}).ValidateBasic()
	}
	err := reject(math.LegacyDec{})
	require.ErrorIs(t, err, types.ErrInvalidSlashFraction)
	require.Contains(t, err.Error(), "slash_fraction is required")
	require.Contains(t, err.Error(), "0 slashes nothing")
	// A client that leaves the field out, or sends it empty, which protobuf
	// does not write, sends a message that decodes to the same missing value.
	bz, merr := proto.Marshal(&distrov2.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", SlashFraction: ""})
	require.NoError(t, merr)
	var m types.MsgRejectChallenge
	require.NoError(t, m.Unmarshal(bz))
	require.ErrorIs(t, m.ValidateBasic(), types.ErrInvalidSlashFraction)
	require.NoError(t, reject(math.LegacyZeroDec()))
	require.NoError(t, reject(math.LegacyOneDec()))
	require.ErrorIs(t, reject(math.LegacyNewDecWithPrec(-1, 2)), types.ErrInvalidSlashFraction)
	require.ErrorIs(t, reject(math.LegacyNewDecWithPrec(101, 2)), types.ErrInvalidSlashFraction)
}

// Each of the seven messages about a challenge needs the challenged
// distribution's type and date: ValidateBasic refuses a missing or badly
// written date with ErrInvalidDate, before anything is read, and leaves
// the type, a missing one included, to the handler.
func TestChallengeMessagesNameTheDistribution(t *testing.T) {
	addr := sample.AccAddress()
	ev := &types.EvidenceInput{Summary: "more"}
	msgs := map[string]func(typ, date string) sdk.HasValidateBasic{
		"add evidence": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgAddChallengeEvidence{Challenger: addr, ChallengeId: 1, DistributionType: typ, Date: date, Evidence: ev}
		},
		"support": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgSupportChallenge{Supporter: addr, ChallengeId: 1, DistributionType: typ, Date: date}
		},
		"withdraw": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgWithdrawChallengeSupport{Supporter: addr, ChallengeId: 1, DistributionType: typ, Date: date}
		},
		"review": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgReviewChallenge{Signer: addr, ChallengeId: 1, DistributionType: typ, Date: date}
		},
		"uphold": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgUpholdChallenge{Signer: addr, ChallengeId: 1, DistributionType: typ, Date: date}
		},
		"reject": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: typ, Date: date, SlashFraction: math.LegacyZeroDec()}
		},
		"close": func(typ, date string) sdk.HasValidateBasic {
			return &types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, DistributionType: typ, Date: date}
		},
	}
	for name, m := range msgs {
		require.NoError(t, m("network", "2026-11-02").ValidateBasic(), name)
		// A missing type passes here: the handler refuses it once it has
		// read the challenge, so its error can give the challenge's own type
		// and date.
		require.NoError(t, m("", "2026-11-02").ValidateBasic(), name)
		require.ErrorIs(t, m("", "02/11/2026").ValidateBasic(), types.ErrInvalidDate, name)
		for _, date := range []string{"", "2026-11-2", "2026-02-30", "02/11/2026"} {
			require.ErrorIs(t, m("network", date).ValidateBasic(), types.ErrInvalidDate, "%s %q", name, date)
		}
	}
	// A filing's bond is compared with challenges.bond by the handler alone,
	// whose error gives the current bond: ValidateBasic passes without one.
	require.NoError(t, (&types.MsgFileChallenge{Challenger: addr, DistributionType: "network", Date: "2026-11-02", Summary: "s"}).ValidateBasic())
}
