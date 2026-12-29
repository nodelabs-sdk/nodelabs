package config

import (
	evmconfig "github.com/cosmos/evm/config"

	clienthelpers "cosmossdk.io/client/v2/helpers"
	sdk "github.com/cosmos/cosmos-sdk/types"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

const (
	// AppName is the name of the application binary.
	AppName = "nodelabsd"

	// DefaultNodeHomeDir is the default home directory name.
	DefaultNodeHomeDir = ".nodelabsd"

	// Bech32Prefix is the bech32 prefix used for account, validator and consensus
	// addresses on the nodelabs chain. Keep this in sync with BECH32_PREFIX in
	// scripts/testnet.sh.
	Bech32Prefix = "nodelabs"

	Bech32PrefixAccAddr  = Bech32Prefix
	Bech32PrefixAccPub   = Bech32Prefix + sdk.PrefixPublic
	Bech32PrefixValAddr  = Bech32Prefix + sdk.PrefixValidator + sdk.PrefixOperator
	Bech32PrefixValPub   = Bech32Prefix + sdk.PrefixValidator + sdk.PrefixOperator + sdk.PrefixPublic
	Bech32PrefixConsAddr = Bech32Prefix + sdk.PrefixValidator + sdk.PrefixConsensus
	Bech32PrefixConsPub  = Bech32Prefix + sdk.PrefixValidator + sdk.PrefixConsensus + sdk.PrefixPublic
)

// MustGetDefaultNodeHome returns the default node home directory.
func MustGetDefaultNodeHome() string {
	defaultNodeHome, err := clienthelpers.GetNodeHomeDirectory(DefaultNodeHomeDir)
	if err != nil {
		panic(err)
	}
	return defaultNodeHome
}

// SetBech32Prefixes installs nodelabs's bech32 prefixes on the global SDK config.
// Upstream's evmconfig.SetBech32Prefixes hard-codes "cosmos"; we override here so
// CLI tooling (keys add, query, tx) emits nodelabs-prefixed addresses.
func SetBech32Prefixes(config *sdk.Config) {
	config.SetBech32PrefixForAccount(Bech32PrefixAccAddr, Bech32PrefixAccPub)
	config.SetBech32PrefixForValidator(Bech32PrefixValAddr, Bech32PrefixValPub)
	config.SetBech32PrefixForConsensusNode(Bech32PrefixConsAddr, Bech32PrefixConsPub)
}

// SetBip44CoinType wraps the cosmos evm config SetBip44CoinType.
var SetBip44CoinType = evmconfig.SetBip44CoinType

// AppConfig is the node's app.toml: the Cosmos SDK's and Cosmos EVM's
// sections, and the distro module's node options (distro.queries).
type AppConfig struct {
	evmconfig.EVMAppConfig `mapstructure:",squash"`

	Distro distrotypes.AppConfig `mapstructure:"distro"`
}

// InitAppConfig is the cosmos evm config InitAppConfig with the distro
// module's section added: the template the node's init command writes
// app.toml with, and the defaults it fills in, so a new node's app.toml has
// distro.queries with each option's default and what it does.
func InitAppConfig(denom string, evmChainID uint64) (string, interface{}) {
	template, evmCfg := evmconfig.InitAppConfig(denom, evmChainID)
	return template + distrotypes.QueryOptionsTemplate, AppConfig{
		EVMAppConfig: evmCfg.(evmconfig.EVMAppConfig),
		Distro:       distrotypes.DefaultAppConfig(),
	}
}

// GetChainIDFromHome wraps the cosmos evm config GetChainIDFromHome.
var GetChainIDFromHome = evmconfig.GetChainIDFromHome
