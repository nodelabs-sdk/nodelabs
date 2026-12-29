package types_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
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
		err = types.ValidateReason("ok"+ch, 100, false)
		require.ErrorIs(t, err, types.ErrInvalidText, cp)
		require.ErrorContains(t, err, "reason has the character "+cp, cp)
	}
	for _, ok := range []string{
		"line one\nline two", "\u00a0x", "\u2029x", "\u202fx", "\u2065x", "\u206ax", "x\u200b", "\u00e9", "\U0001F600",
	} {
		require.NoError(t, types.CheckText("summary", ok, true, types.ErrInvalidChallenge), "%q", ok)
	}
	// Required: white space and zero-width characters alone are not enough.
	for _, blank := range []string{"", " ", "\n", " \n ", "\u200b", "\u200b\u200c\u200d\u2060\ufeff", "\u00a0", "\u3000"} {
		require.ErrorIs(t, types.CheckText("reason", blank, true, types.ErrInvalidReason), types.ErrInvalidReason, "%q", blank)
		// Optional: empty is fine, and text with nothing visible is not.
		err := types.CheckText("reason", blank, false, types.ErrInvalidReason)
		if blank == "" {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, types.ErrInvalidReason, "optional %q", blank)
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
// U+202E is refused.
func TestChallengeMessagesTextRule(t *testing.T) {
	addr := sample.AccAddress()
	file := func(s string) error {
		return (&types.MsgFileChallenge{Challenger: addr, DistributionType: "network", Date: "2026-11-02", Summary: s}).ValidateBasic()
	}
	add := func(s string) error {
		return (&types.MsgAddChallengeEvidence{Challenger: addr, ChallengeId: 1, Summary: s}).ValidateBasic()
	}
	rulings := map[string]func(string) error{
		"uphold": func(r string) error {
			return (&types.MsgUpholdChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: r}).ValidateBasic()
		},
		"reject": func(r string) error {
			return (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: r, SlashFraction: math.LegacyZeroDec()}).ValidateBasic()
		},
		"close": func(r string) error {
			return (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: r, SlashFraction: math.LegacyZeroDec()}).ValidateBasic()
		},
	}
	optional := map[string]func(string) error{
		"review": func(r string) error {
			return (&types.MsgReviewChallenge{Signer: addr, ChallengeId: 1, Reason: r}).ValidateBasic()
		},
		"extend": func(r string) error {
			return (&types.MsgExtendChallengePeriod{Signer: addr, DistributionType: "network", Date: "2026-11-02",
				MinRemaining: time.Hour, Reason: r}).ValidateBasic()
		},
	}

	require.NoError(t, file("node X is paid twice\nsee the tree"))
	require.NoError(t, add("node X is paid twice\nsee the tree"))
	require.ErrorIs(t, file("\u200b"), types.ErrInvalidChallenge)
	require.ErrorIs(t, add("\u200b"), types.ErrInvalidEvidence)
	for _, bad := range []string{"a\rb", "a\x00b", "a\x1bb", "a\u202eb"} {
		require.ErrorIs(t, file(bad), types.ErrInvalidText, "%q", bad)
		require.ErrorIs(t, add(bad), types.ErrInvalidText, "%q", bad)
		for name, rule := range rulings {
			require.ErrorIs(t, rule(bad), types.ErrInvalidText, "%s %q", name, bad)
		}
		for name, m := range optional {
			require.ErrorIs(t, m(bad), types.ErrInvalidText, "%s %q", name, bad)
		}
	}
	for name, rule := range rulings {
		require.NoError(t, rule(""), name+": a resolution summary is optional")
		require.ErrorIs(t, rule("\u200b"), types.ErrInvalidResolution, name)
		require.NoError(t, rule("checked\nfine"), name)
	}
	for name, m := range optional {
		require.NoError(t, m(""), name)
		require.ErrorIs(t, m("\u200b"), types.ErrInvalidReason, name+": an optional reason is empty or says something")
		require.NoError(t, m("looking\ninto it"), name)
	}
}

// A negative min_remaining is refused before it reaches the chain, on a
// ruling and on an extension. Zero passes ValidateBasic on a ruling: the
// handler checks it against extensions.challenge.min.
func TestNegativeMinRemainingRefused(t *testing.T) {
	addr := sample.AccAddress()
	neg, zero := -time.Second, time.Duration(0)
	require.ErrorIs(t, (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec(),
		MinRemaining: &neg}).ValidateBasic(), types.ErrInvalidDuration)
	require.ErrorIs(t, (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec(),
		MinRemaining: &neg}).ValidateBasic(), types.ErrInvalidDuration)
	require.NoError(t, (&types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec(),
		MinRemaining: &zero}).ValidateBasic())
	require.NoError(t, (&types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, ResolutionSummary: "r", SlashFraction: math.LegacyZeroDec()}).ValidateBasic())
	require.ErrorIs(t, (&types.MsgExtendChallengePeriod{Signer: addr, DistributionType: "network", Date: "2026-11-02",
		MinRemaining: neg}).ValidateBasic(), types.ErrInvalidDuration)
}
