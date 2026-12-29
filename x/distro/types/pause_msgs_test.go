package types_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func durOf(d time.Duration) *time.Duration { return &d }

// A pause names its first paused date or none (every date); a date that
// isn't YYYY-MM-DD fails with ErrInvalidDate.
func TestPauseValidateBasic(t *testing.T) {
	signer := sample.AccAddress()
	for _, from := range []string{"", "2026-11-20"} {
		require.NoError(t, (&types.MsgPauseDistributions{Signer: signer, DistributionType: "network", FromDate: from}).ValidateBasic(), from)
	}
	require.ErrorIs(t, (&types.MsgPauseDistributions{Signer: signer, DistributionType: "network", FromDate: "2026-11-31"}).ValidateBasic(), types.ErrInvalidDate)
	require.Error(t, (&types.MsgPauseDistributions{Signer: "nope", DistributionType: "network"}).ValidateBasic())
	require.Error(t, (&types.MsgPauseDistributions{Signer: signer, DistributionType: ""}).ValidateBasic())
}

// A resume's four rows: through_date alone releases through it, resume_all
// alone ends the pause, both or neither fail with ErrInvalidResumeDate.
// through_date must be a date, and a negative time fails with
// ErrInvalidDuration; 0 and any other time pass here, the handler checking
// them against extensions.resume.
func TestResumeValidateBasic(t *testing.T) {
	signer := sample.AccAddress()
	msg := func(through string, all bool) *types.MsgResumeDistributions {
		return &types.MsgResumeDistributions{Signer: signer, DistributionType: "network", ThroughDate: through, ResumeAll: all}
	}
	require.NoError(t, msg("2026-11-20", false).ValidateBasic(), "through_date alone")
	require.NoError(t, msg("", true).ValidateBasic(), "resume_all alone")
	require.ErrorIs(t, msg("2026-11-20", true).ValidateBasic(), types.ErrInvalidResumeDate, "both")
	require.ErrorIs(t, msg("", false).ValidateBasic(), types.ErrInvalidResumeDate, "neither")
	require.ErrorIs(t, msg("2026-11-31", false).ValidateBasic(), types.ErrInvalidDate)

	d, given, err := msg("2026-11-20", false).ThroughDay()
	require.NoError(t, err)
	require.True(t, given)
	require.Equal(t, "2026-11-20", types.DateFromDay(d))
	_, given, err = msg("", true).ThroughDay()
	require.NoError(t, err)
	require.False(t, given)

	for _, d := range []time.Duration{0, time.Second, 90 * types.Day} {
		m := msg("", true)
		m.MinVotingPeriodRemaining, m.MinChallengePeriodRemaining = durOf(d), durOf(d)
		require.NoError(t, m.ValidateBasic(), d)
	}
	m := msg("", true)
	m.MinVotingPeriodRemaining = durOf(-time.Second)
	require.ErrorIs(t, m.ValidateBasic(), types.ErrInvalidDuration)
	m = msg("", true)
	m.MinChallengePeriodRemaining = durOf(-time.Second)
	require.ErrorIs(t, m.ValidateBasic(), types.ErrInvalidDuration)
}

// ValidateResumeRemaining: not given passes; a time from
// extensions.resume.min to extensions.resume.max passes; below or above
// fails with ErrInvalidDuration and a text naming the limit; 0 fails unless
// the minimum is 0.
func TestValidateResumeRemaining(t *testing.T) {
	r := types.ExtensionRange{Min: 6 * time.Hour, Max: 30 * types.Day}
	require.NoError(t, types.ValidateResumeRemaining("x", nil, r))
	for _, d := range []time.Duration{r.Min, r.Min + time.Second, r.Max} {
		require.NoError(t, types.ValidateResumeRemaining("x", durOf(d), r), d)
	}
	for _, c := range []struct {
		d    time.Duration
		text string
	}{
		{r.Min - time.Second, "x 5h59m59s is less than extensions.resume.min 6h0m0s"},
		{0, "x 0s is less than extensions.resume.min 6h0m0s"},
		{r.Max + time.Second, "x 720h0m1s is more than extensions.resume.max 720h0m0s"},
	} {
		err := types.ValidateResumeRemaining("x", durOf(c.d), r)
		require.ErrorIs(t, err, types.ErrInvalidDuration)
		require.ErrorContains(t, err, c.text)
	}
	r.Min = 0
	require.NoError(t, types.ValidateResumeRemaining("x", durOf(0), r))
}
