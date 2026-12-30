package distro

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"
	"cosmossdk.io/client/v2/autocli/flag"

	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"

	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
)

// rpcOptions returns the autocli options of method, or nil.
func rpcOptions(cmds []*autocliv1.RpcCommandOptions, method string) *autocliv1.RpcCommandOptions {
	for _, c := range cmds {
		if c.RpcMethod == method {
			return c
		}
	}
	return nil
}

// The autocli commands about a challenge (support, withdraw, review and
// uphold) take the challenge id, then the challenged distribution's type and
// date, which build into the message; uphold-challenge has the resolution
// summary and URI as optional flags, and review-challenge no reason. Filing
// and adding evidence are custom commands (client/cli). The supporters
// query is challenge-supporters.
func TestAutoCLIChallengeCommands(t *testing.T) {
	opts := NewAppModule(nil, keeper.Keeper{}).AutoCLIOptions()
	tx, q := opts.Tx.RpcCommandOptions, opts.Query.RpcCommandOptions
	b := autocliQueryFlagBuilder()

	for method, use := range map[string]string{
		"SupportChallenge": "support-challenge", "WithdrawChallengeSupport": "withdraw-challenge-support",
		"ReviewChallenge": "review-challenge", "UpholdChallenge": "uphold-challenge",
	} {
		o := rpcOptions(tx, method)
		require.NotNil(t, o, method)
		require.Equal(t, use+" [challenge-id] [distribution-type] [date]", o.Use)
		mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("distro.v2.Msg" + method))
		require.NoError(t, err)
		fs := (&cobra.Command{}).Flags()
		ctx := context.Background()
		binder, err := b.AddMessageFlags(&ctx, fs, mt, o)
		require.NoError(t, err, method)
		require.Nil(t, fs.Lookup("reason"), "%s takes no reason", method)
		m, err := binder.BuildMessage([]string{"7", "network", "2026-11-14"})
		require.NoError(t, err, method)
		fields := m.Descriptor().Fields()
		require.Equal(t, uint64(7), m.Get(fields.ByName("challenge_id")).Uint(), method)
		require.Equal(t, "network", m.Get(fields.ByName("distribution_type")).String(), method)
		require.Equal(t, "2026-11-14", m.Get(fields.ByName("date")).String(), method)
	}
	uphold := rpcOptions(tx, "UpholdChallenge")
	require.Contains(t, uphold.FlagOptions, "resolution_summary")
	require.Contains(t, uphold.FlagOptions, "resolution_uri")
	for _, method := range []string{"FileChallenge", "AddChallengeEvidence", "RejectChallenge", "CloseChallenge"} {
		o := rpcOptions(tx, method)
		require.True(t, o != nil && o.Skip, "%s uses its own command", method)
	}

	supporters := rpcOptions(q, "ChallengeSupporters")
	require.NotNil(t, supporters)
	require.Equal(t, "challenge-supporters [challenge-id]", supporters.Use)
	require.Nil(t, rpcOptions(q, "ChallengeSupports"))
}

// pause-distributions takes the type and --from-date; resume-distributions
// the type, --through-date or --resume-all, and the two optional durations.
// Neither has a reason, an effective day or an extend flag.
func TestAutoCLIPauseResumeCommands(t *testing.T) {
	tx := NewAppModule(nil, keeper.Keeper{}).AutoCLIOptions().Tx.RpcCommandOptions
	b := autocliQueryFlagBuilder()
	build := func(method string, flags ...string) protoreflect.Message {
		t.Helper()
		o := rpcOptions(tx, method)
		require.NotNil(t, o, method)
		require.Equal(t, []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}}, o.PositionalArgs, method)
		mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("distro.v2.Msg" + method))
		require.NoError(t, err)
		fs := (&cobra.Command{}).Flags()
		ctx := context.Background()
		binder, err := b.AddMessageFlags(&ctx, fs, mt, o)
		require.NoError(t, err, method)
		for _, gone := range []string{"reason", "effective-day", "extend"} {
			require.Nil(t, fs.Lookup(gone), "%s has no --%s", method, gone)
		}
		for name := range o.FlagOptions {
			require.NotNil(t, mt.Descriptor().Fields().ByName(protoreflect.Name(name)), "%s: %s", method, name)
		}
		require.NoError(t, fs.Parse(flags))
		m, err := binder.BuildMessage([]string{"network"})
		require.NoError(t, err, method)
		require.Equal(t, "network", m.Get(m.Descriptor().Fields().ByName("distribution_type")).String())
		return m
	}
	get := func(m protoreflect.Message, name string) protoreflect.Value {
		return m.Get(m.Descriptor().Fields().ByName(protoreflect.Name(name)))
	}

	p := build("PauseDistributions", "--from-date", "2026-11-20")
	require.Equal(t, "2026-11-20", get(p, "from_date").String())

	r := build("ResumeDistributions", "--through-date", "2026-11-21", "--min-voting-period-remaining", "24h",
		"--min-challenge-period-remaining", "12h")
	require.Equal(t, "2026-11-21", get(r, "through_date").String())
	require.False(t, get(r, "resume_all").Bool())
	durations := map[string]int64{"min_voting_period_remaining": 86400, "min_challenge_period_remaining": 43200}
	for name, seconds := range durations {
		d := get(r, name).Message()
		require.Equal(t, seconds, d.Get(d.Descriptor().Fields().ByName("seconds")).Int(), name)
	}
	r = build("ResumeDistributions", "--resume-all")
	require.True(t, get(r, "resume_all").Bool())
	require.Empty(t, get(r, "through_date").String())
	for name := range durations {
		require.False(t, r.Has(r.Descriptor().Fields().ByName(protoreflect.Name(name))), "%s not given", name)
	}
}

// Every Query method has a command or is the custom claimed-rewards command,
// every positional argument names a field of its request, and the flags of
// each command build from the request descriptor.
func TestAutoCLIQueryCommandsBuild(t *testing.T) {
	opts := NewAppModule(nil, keeper.Keeper{}).AutoCLIOptions()
	b := autocliQueryFlagBuilder()

	service, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(distrov2.Query_ServiceDesc.ServiceName))
	require.NoError(t, err)
	methods := service.(protoreflect.ServiceDescriptor).Methods()
	for i := 0; i < methods.Len(); i++ {
		m := methods.Get(i)
		name := string(m.Name())
		o := rpcOptions(opts.Query.RpcCommandOptions, name)
		if name == "ClaimedRewards" {
			require.True(t, o != nil && o.Skip, "ClaimedRewards uses its own command")
			continue
		}
		require.NotNil(t, o, "no command for %s", name)
		for _, a := range o.PositionalArgs {
			require.NotNil(t, m.Input().Fields().ByName(protoreflect.Name(a.ProtoField)),
				"%s: no field %s", name, a.ProtoField)
		}
		mt, err := protoregistry.GlobalTypes.FindMessageByName(m.Input().FullName())
		require.NoError(t, err)
		ctx := context.Background()
		_, err = b.AddMessageFlags(&ctx, (&cobra.Command{}).Flags(), mt, o)
		require.NoError(t, err, name)
	}
	for _, o := range opts.Query.RpcCommandOptions {
		require.NotNil(t, methods.ByName(protoreflect.Name(o.RpcMethod)), "command for unknown method %s", o.RpcMethod)
	}
}

// --status takes several short names on distributions and challenges, and a
// round is the positional argument after the date.
func TestAutoCLIQueryArguments(t *testing.T) {
	opts := NewAppModule(nil, keeper.Keeper{}).AutoCLIOptions()
	b := autocliQueryFlagBuilder()

	parse := func(method string, args []string, flags ...string) protoreflect.Message {
		t.Helper()
		o := rpcOptions(opts.Query.RpcCommandOptions, method)
		require.NotNil(t, o)
		mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("distro.v2.Query" + method + "Request"))
		require.NoError(t, err)
		fs := (&cobra.Command{}).Flags()
		ctx := context.Background()
		binder, err := b.AddMessageFlags(&ctx, fs, mt, o)
		require.NoError(t, err)
		require.NoError(t, fs.Parse(flags))
		msg, err := binder.BuildMessage(args)
		require.NoError(t, err)
		return msg
	}

	d := parse("Distributions", nil, "--status", "voting", "--status", "approved", "--from-date", "2026-11-14")
	var got distrov2.QueryDistributionsRequest
	proto.Merge(&got, d.Interface())
	require.Equal(t, []distrov2.DistributionStatus{
		distrov2.DistributionStatus_DISTRIBUTION_STATUS_VOTING,
		distrov2.DistributionStatus_DISTRIBUTION_STATUS_APPROVED,
	}, got.Status)
	require.Equal(t, "2026-11-14", got.FromDate)

	d = parse("Distributions", nil, "--status", "finalized")
	got = distrov2.QueryDistributionsRequest{}
	proto.Merge(&got, d.Interface())
	require.Equal(t, []distrov2.DistributionStatus{distrov2.DistributionStatus_DISTRIBUTION_STATUS_FINALIZED}, got.Status)

	c := parse("Challenges", []string{"network", "2026-11-14"}, "--status", "open", "--status", "under-review")
	var ch distrov2.QueryChallengesRequest
	proto.Merge(&ch, c.Interface())
	require.Equal(t, "network", ch.DistributionType)
	require.Equal(t, "2026-11-14", ch.Date)
	require.Equal(t, []distrov2.ChallengeStatus{
		distrov2.ChallengeStatus_CHALLENGE_STATUS_OPEN,
		distrov2.ChallengeStatus_CHALLENGE_STATUS_UNDER_REVIEW,
	}, ch.Status)

	for _, method := range []string{"Votes", "VoteSummary", "CandidateRoots", "Tally", "RootTallies", "DistributionRound"} {
		m := parse(method, []string{"network", "2026-11-14", "3"})
		fields := m.Descriptor().Fields()
		require.Equal(t, "network", m.Get(fields.ByName("distribution_type")).String(), method)
		require.Equal(t, "2026-11-14", m.Get(fields.ByName("date")).String(), method)
		require.Equal(t, uint64(3), m.Get(fields.ByName("round")).Uint(), method)
	}

	p := parse("TallyPreview", []string{"network", "2026-11-14"})
	var preview distrov2.QueryTallyPreviewRequest
	proto.Merge(&preview, p.Interface())
	require.Equal(t, "network", preview.DistributionType)
	require.Equal(t, "2026-11-14", preview.Date)

	s := parse("ChallengeSupport", []string{"7"})
	var support distrov2.QueryChallengeSupportRequest
	proto.Merge(&support, s.Interface())
	require.Equal(t, uint64(7), support.ChallengeId)

	for _, method := range []string{"FinalizationPreview", "DistributionAudit"} {
		m := parse(method, []string{"network", "2026-11-14"})
		fields := m.Descriptor().Fields()
		require.Equal(t, "network", m.Get(fields.ByName("distribution_type")).String(), method)
		require.Equal(t, "2026-11-14", m.Get(fields.ByName("date")).String(), method)
	}

	parse("ModuleAudit", nil)
}

func autocliQueryFlagBuilder() *flag.Builder {
	return &flag.Builder{
		TypeResolver:          protoregistry.GlobalTypes,
		FileResolver:          protoregistry.GlobalFiles,
		AddressCodec:          addresscodec.NewBech32Codec("cosmos"),
		ValidatorAddressCodec: addresscodec.NewBech32Codec("cosmosvaloper"),
		ConsensusAddressCodec: addresscodec.NewBech32Codec("cosmosvalcons"),
	}
}
