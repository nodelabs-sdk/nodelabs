package types

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The node options (Technical reference 9): each node's operator sets them in
// the distro.queries section of that node's app.toml. They change only which
// queries the node answers and how large a page it returns, never the
// chain's state, so nodes can differ. The keeper keeps them in memory only:
// no message, block step, genesis or audit reads them, and they are not part
// of the coded configuration (Config).
const (
	// QueryOptionMaxPageSize is the most entries one page of a paged query
	// returns. A larger limit fails with ErrPageTooLarge.
	QueryOptionMaxPageSize = "distro.queries.max-page-size"
	// QueryOptionModuleAudit turns the ModuleAudit query on.
	QueryOptionModuleAudit = "distro.queries.module-audit"
	// QueryOptionDistributionAudit turns the DistributionAudit query on.
	QueryOptionDistributionAudit = "distro.queries.distribution-audit"
	// QueryOptionTallyPreview turns the TallyPreview query on.
	QueryOptionTallyPreview = "distro.queries.tally-preview"
	// QueryOptionChallengeSupport turns the ChallengeSupport query on.
	QueryOptionChallengeSupport = "distro.queries.challenge-support"
)

// RetiredQueryOptions are option keys the module once read and no longer
// does, each with the key that replaced it. A node whose app options still
// turn one on does not start (ReadQueryOptions), so a query its operator
// turned on is never left off without a word. One set to false, as the
// app.toml a node's init wrote before the rename has it, is ignored: the
// query it named is off by default.
var RetiredQueryOptions = []struct{ Key, ReplacedBy string }{
	{"distro.queries.audit", QueryOptionModuleAudit},
}

const (
	// DefaultMaxPageSize is max-page-size when it is not set.
	DefaultMaxPageSize = 1000
	// MinMaxPageSize is the smallest max-page-size a node starts with, so
	// every node allows a page of 100, the default page.
	MinMaxPageSize = 100
	// DefaultPageSize is the page a paged query returns when the request
	// sends no limit.
	DefaultPageSize = 100
)

// QueryOptions are a node's query options, the distro.queries section of its
// app.toml. Its zero value is not valid: start from DefaultQueryOptions.
type QueryOptions struct {
	// MaxPageSize is the most entries a page of any paged query of the
	// module returns, at least MinMaxPageSize.
	MaxPageSize uint64 `mapstructure:"max-page-size"`
	// ModuleAudit, DistributionAudit, TallyPreview and ChallengeSupport turn
	// those queries on. Each is off by default.
	ModuleAudit       bool `mapstructure:"module-audit"`
	DistributionAudit bool `mapstructure:"distribution-audit"`
	TallyPreview      bool `mapstructure:"tally-preview"`
	ChallengeSupport  bool `mapstructure:"challenge-support"`
}

// DefaultQueryOptions are the options of a node whose app.toml does not set
// them: pages of up to 1,000 entries, and ModuleAudit, DistributionAudit,
// TallyPreview and ChallengeSupport off.
func DefaultQueryOptions() QueryOptions {
	return QueryOptions{MaxPageSize: DefaultMaxPageSize}
}

// Validate checks the options a node starts with: max-page-size must be at
// least MinMaxPageSize.
func (o QueryOptions) Validate() error {
	if o.MaxPageSize < MinMaxPageSize {
		return fmt.Errorf("%s is %d in app.toml, but it must be at least %d: every node answers pages of %d entries, the page a request with no limit gets",
			QueryOptionMaxPageSize, o.MaxPageSize, MinMaxPageSize, DefaultPageSize)
	}
	return nil
}

// AppOptions is how an app's options are read: the Cosmos SDK's
// servertypes.AppOptions, which a node builds from its app.toml, flags and
// environment, has this method.
type AppOptions interface {
	Get(key string) any
}

// ReadQueryOptions reads a node's query options from its app options, the
// servertypes.AppOptions the node's app constructor is given: each option
// not set keeps its default (DefaultQueryOptions). A value of the wrong
// kind, or a max-page-size below MinMaxPageSize, is an error that names the
// option, and the node must not start with it. So is a retired option set to
// true (RetiredQueryOptions), such as distro.queries.audit: the error names
// the option that replaced it. A retired option set to false is ignored. A
// nil opts gives the defaults.
//
// An app passes the result to Keeper.SetQueryOptions once, when it is built.
func ReadQueryOptions(opts AppOptions) (QueryOptions, error) {
	o := DefaultQueryOptions()
	if opts == nil {
		return o, nil
	}
	for _, r := range RetiredQueryOptions {
		v := opts.Get(r.Key)
		if v == nil {
			continue
		}
		on, err := optionBool(v)
		if err != nil {
			return o, fmt.Errorf("%s in app.toml: %w", r.Key, err)
		}
		if on {
			return o, fmt.Errorf("%s = true in app.toml is no longer read: it was renamed %s; set %s = true instead and remove %s",
				r.Key, r.ReplacedBy, r.ReplacedBy, r.Key)
		}
	}
	if v := opts.Get(QueryOptionMaxPageSize); v != nil {
		n, err := optionUint(v)
		if err != nil {
			return o, fmt.Errorf("%s in app.toml: %w", QueryOptionMaxPageSize, err)
		}
		o.MaxPageSize = n
	}
	for _, b := range []struct {
		key string
		dst *bool
	}{
		{QueryOptionModuleAudit, &o.ModuleAudit},
		{QueryOptionDistributionAudit, &o.DistributionAudit},
		{QueryOptionTallyPreview, &o.TallyPreview},
		{QueryOptionChallengeSupport, &o.ChallengeSupport},
	} {
		v := opts.Get(b.key)
		if v == nil {
			continue
		}
		on, err := optionBool(v)
		if err != nil {
			return o, fmt.Errorf("%s in app.toml: %w", b.key, err)
		}
		*b.dst = on
	}
	return o, o.Validate()
}

// optionUint reads a whole number as app.toml, a flag or the environment
// gives it.
func optionUint(v any) (uint64, error) {
	switch n := v.(type) {
	case int:
		return nonNegative(int64(n))
	case int8:
		return nonNegative(int64(n))
	case int16:
		return nonNegative(int64(n))
	case int32:
		return nonNegative(int64(n))
	case int64:
		return nonNegative(n)
	case uint:
		return uint64(n), nil
	case uint8:
		return uint64(n), nil
	case uint16:
		return uint64(n), nil
	case uint32:
		return uint64(n), nil
	case uint64:
		return n, nil
	case float64:
		if n < 0 || n != math.Trunc(n) || n > math.MaxUint64 {
			return 0, fmt.Errorf("%v is not a whole number of entries", n)
		}
		return uint64(n), nil
	case string:
		u, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a whole number of entries", n)
		}
		return u, nil
	}
	return 0, fmt.Errorf("%v (%T) is not a whole number of entries", v, v)
}

func nonNegative(n int64) (uint64, error) {
	if n < 0 {
		return 0, fmt.Errorf("%d is not a whole number of entries", n)
	}
	return uint64(n), nil
}

// optionBool reads true or false as app.toml, a flag or the environment
// gives it.
func optionBool(v any) (bool, error) {
	switch b := v.(type) {
	case bool:
		return b, nil
	case string:
		on, err := strconv.ParseBool(strings.TrimSpace(b))
		if err != nil {
			return false, fmt.Errorf("%q is not true or false", b)
		}
		return on, nil
	}
	return false, fmt.Errorf("%v (%T) is not true or false", v, v)
}

// QueryOptionsTemplate is the distro.queries section of app.toml, as the
// app's config template writes it with a node's options: an app adds it to
// its template, with a field of type AppConfig named Distro in the config it
// renders the template with, so that the node's init command writes the
// section with its defaults (DefaultAppConfig).
const QueryOptionsTemplate = `
###############################################################################
###                          Distro Module Queries                          ###
###############################################################################

[distro.queries]

# max-page-size is the most entries one page of any paged query of the distro
# module returns. Asking for more fails with ErrPageTooLarge, which gives this
# number; the answer is never cut short instead. At least 100. It is this
# node's own choice and never affects the chain.
max-page-size = {{ .Distro.Queries.MaxPageSize }}

# module-audit turns on the ModuleAudit query, which checks everything the
# module has stored. It reads everything, so it can take a long time and slow
# this node. Off by default. Leave it off on a public node, where anyone could
# send it again and again. It never affects the chain or other nodes. Up to
# v0.4.3-alpha.12 it was called audit: a node whose app.toml still has
# audit = true does not start, and audit = false is ignored.
module-audit = {{ .Distro.Queries.ModuleAudit }}

# distribution-audit turns on the DistributionAudit query, which checks
# everything stored for one distribution and counts its records. It reads all
# of the distribution's votes, vote counters and claim chunks each time. Off
# by default. Leave it off on a public node, where anyone could send it again
# and again. It never affects the chain or other nodes.
distribution-audit = {{ .Distro.Queries.DistributionAudit }}

# tally-preview turns on the TallyPreview query, which works out what a
# distribution's tally would find if it ran now. It reads every vote in the
# round and each voter's weights, and every license holder if the license
# group is enabled. Off by default. Leave it off on a public node, where
# anyone could send it again and again. It never affects the chain or other
# nodes.
tally-preview = {{ .Distro.Queries.TallyPreview }}

# challenge-support turns on the ChallengeSupport query, which works out how
# much weight supports a challenge now. It reads the weights of every
# supporter, and there is no limit on how many there can be. Off by default.
# Leave it off on a public node, where anyone could send it again and again.
# It never affects the chain or other nodes.
challenge-support = {{ .Distro.Queries.ChallengeSupport }}
`

// AppConfig is the module's section of app.toml, distro, for an app's
// config struct: a field `Distro AppConfig mapstructure:"distro"` beside
// the SDK's own, rendered with QueryOptionsTemplate.
type AppConfig struct {
	Queries QueryOptions `mapstructure:"queries"`
}

// DefaultAppConfig is the distro section a node's init command writes.
func DefaultAppConfig() AppConfig { return AppConfig{Queries: DefaultQueryOptions()} }
