#!/bin/bash

# Single-node local testnet for nodelabsd.
# Usage: ./scripts/testnet.sh [-y]
#   -y   Overwrite existing chain data without prompt
#
# Environment:
#   GENESIS_TIME  Optional RFC 3339 UTC time, e.g. 2026-12-01T23:59:50Z, for
#                 the chain's genesis and so its first block. A time before
#                 the last midnight makes the second block cross it, and the
#                 distro module then records those days, creates their
#                 distributions and opens them for voting at once, as after
#                 a halt, instead of at the next real midnight UTC.
#   DISTRO_VOTING_PERIOD_HOURS, DISTRO_MIN_VOTING_MARGIN_MINUTES,
#   DISTRO_TALLY_INTERVAL_MINUTES
#                 Optional distro voting period (1-720, default 72), margin
#                 (0-60, default 10) and tally interval (1-1440, default
#                 60). With 1, 60 and 1 and a GENESIS_TIME days back, the
#                 past days' distributions are tallied from their opening
#                 and every minute after, so a date can be voted to
#                 approval in minutes.
#
# Tallies (distro stage 4) count license weight and validator power. The
# license weights are set here: each nodelabs.node license weighs 1. An
# operator votes through a voting agent, one of its active nodes, so a
# validator votes only once its operator account holds a license, has
# activated a node and has authorised it (MsgAuthorizeVotingAgent).

set -e

BINARY="nodelabsd"
CHAINID="nodelabs"
EVM_CHAINID=262144
MONIKER="nodelabs-testnode"
KEYRING="test"
KEYALGO="eth_secp256k1"
LOGLEVEL="info"
CHAINDIR="$HOME/.nodelabsd"
DENOM="anodelabs"
BASEFEE=10000000
# Bech32 account prefix the binary uses. Compiled in via evmconfig.SetBech32Prefixes
# (see config/config.go); declared here so the script and downstream tooling agree
# on it. Update both this var AND the Go side if the prefix ever changes.
BECH32_PREFIX="nodelabs"
# Bech32 address set as the owner of the x/license and x/network modules at
# genesis. The owner is the only signer allowed to grant and revoke access
# within a module, or to hand it over.
LICENSES_OWNER="nodelabs1trg2p4ugswx8p0ywqpg2wrhgddknh0jqse4eys"

CONFIG_TOML="$CHAINDIR/config/config.toml"
APP_TOML="$CHAINDIR/config/app.toml"
GENESIS="$CHAINDIR/config/genesis.json"
TMP_GENESIS="$CHAINDIR/config/tmp_genesis.json"

# ---------- Dependency checks ----------
command -v jq >/dev/null 2>&1 || { echo >&2 "jq is required but not installed. Install it: brew install jq"; exit 1; }
# `go install` drops the binary in GOBIN (default GOPATH/bin), which is often
# not on PATH; add it so `make sh-testnet` works out of the box.
if command -v go >/dev/null 2>&1; then
  GOBIN_DIR="$(go env GOBIN)"
  [ -z "$GOBIN_DIR" ] && GOBIN_DIR="$(go env GOPATH)/bin"
  PATH="$PATH:$GOBIN_DIR"
fi
command -v "$BINARY" >/dev/null 2>&1 || { echo >&2 "$BINARY not found in PATH. Run 'make install' first or let 'make sh-testnet' handle it."; exit 1; }

# ---------- Flags ----------
overwrite=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    -y) overwrite="y"; shift ;;
    -n) overwrite="n"; shift ;;
    *) echo "Unknown flag: $1"; exit 1 ;;
  esac
done

# Prompt if data dir already exists and no flag was given
if [[ -z "$overwrite" ]]; then
  if [ -d "$CHAINDIR" ]; then
    printf "\nExisting chain data found at '%s'.\nOverwrite and start fresh? [y/n] " "$CHAINDIR"
    read -r overwrite
  else
    overwrite="y"
  fi
fi

# ---------- Setup ----------
if [[ "$overwrite" == "y" || "$overwrite" == "Y" ]]; then
  echo "==> Removing old chain data..."
  rm -rf "$CHAINDIR"

  echo "==> Configuring client..."
  $BINARY config set client chain-id "$CHAINID" --home "$CHAINDIR"
  $BINARY config set client keyring-backend "$KEYRING" --home "$CHAINDIR"

  # ---------- Validator key ----------
  VAL_KEY="validator"
  VAL_MNEMONIC="gesture inject test cycle original hollow east ridge hen combine junk child bacon zero hope comfort vacuum milk pitch cage oppose unhappy lunar seat"

  echo "==> Adding validator key..."
  echo "$VAL_MNEMONIC" | $BINARY keys add "$VAL_KEY" --recover --keyring-backend "$KEYRING" --algo "$KEYALGO" --home "$CHAINDIR"

  # ---------- Dev accounts ----------
  DEV0_MNEMONIC="copper push brief egg scan entry inform record adjust fossil boss egg comic alien upon aspect dry avoid interest fury window hint race symptom"
  DEV1_MNEMONIC="maximum display century economy unlock van census kite error heart snow filter midnight usage egg venture cash kick motor survey drastic edge muffin visual"

  echo "==> Adding dev accounts..."
  echo "$DEV0_MNEMONIC" | $BINARY keys add dev0 --recover --keyring-backend "$KEYRING" --algo "$KEYALGO" --home "$CHAINDIR"
  echo "$DEV1_MNEMONIC" | $BINARY keys add dev1 --recover --keyring-backend "$KEYRING" --algo "$KEYALGO" --home "$CHAINDIR"

  # ---------- Init chain ----------
  echo "==> Initializing chain..."
  echo "$VAL_MNEMONIC" | $BINARY init "$MONIKER" -o --chain-id "$CHAINID" --home "$CHAINDIR" --recover

  # ---------- Genesis customizations ----------
  echo "==> Customizing genesis..."

  # Set bond denom
  jq '.app_state["staking"]["params"]["bond_denom"]="'"$DENOM"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Set gov deposit denom
  jq '.app_state["gov"]["params"]["min_deposit"][0]["denom"]="'"$DENOM"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  jq '.app_state["gov"]["params"]["expedited_min_deposit"][0]["denom"]="'"$DENOM"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Set EVM denom
  jq '.app_state["evm"]["params"]["evm_denom"]="'"$DENOM"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Set mint denom
  jq '.app_state["mint"]["params"]["mint_denom"]="'"$DENOM"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Seed the genesis base fee to $BASEFEE. Without this the feemarket default
  # (1 gwei) applies and low-priced txs are silently excluded from proposals
  # until the base fee decays below their gas price (~90 empty blocks) —
  # CheckTx accepts them, proposal verification drops them.
  jq '.app_state["feemarket"]["params"]["base_fee"]="'"$BASEFEE"'.000000000000000000"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Bank denom metadata
  jq '.app_state["bank"]["denom_metadata"]=[{
    "description": "The native token of the Nodelabs chain.",
    "denom_units": [
      {"denom": "'"$DENOM"'", "exponent": 0, "aliases": ["attoatom"]},
      {"denom": "atom", "exponent": 18, "aliases": []}
    ],
    "base": "'"$DENOM"'",
    "display": "atom",
    "name": "Atom",
    "symbol": "ATOM",
    "uri": "",
    "uri_hash": ""
  }]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Enable all static precompiles. Must include the license precompile (0x1900)
  # so callers can dispatch into x/license via the EVM.
  jq '.app_state["evm"]["params"]["active_static_precompiles"]=[
    "0x0000000000000000000000000000000000000100",
    "0x0000000000000000000000000000000000000400",
    "0x0000000000000000000000000000000000000800",
    "0x0000000000000000000000000000000000000801",
    "0x0000000000000000000000000000000000000802",
    "0x0000000000000000000000000000000000000803",
    "0x0000000000000000000000000000000000000804",
    "0x0000000000000000000000000000000000000805",
    "0x0000000000000000000000000000000000000806",
    "0x0000000000000000000000000000000000000807",
    "0x6E6F64656c616273000000000000000000000001"
  ]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # ERC20 native precompile & token pair
  jq '.app_state.erc20.native_precompiles=["0xEeeeeEeeeEeEeeEeEeEeeEEEeeeeEeeeeeeeEEeE"]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  jq '.app_state.erc20.token_pairs=[{
    "contract_owner": 1,
    "erc20_address": "0xEeeeeEeeeEeEeeEeEeEeeEEEeeeeEeeeeeeeEEeE",
    "denom": "'"$DENOM"'",
    "enabled": true
  }]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Set the license and network module owners.
  jq '.app_state["license"]["params"]["owner"]="'"$LICENSES_OWNER"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  jq '.app_state["network"]["params"]["owner"]="'"$LICENSES_OWNER"'"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Seed the nodelabs.node license type. max_supply="0" means unlimited.
  # License types listed in genesis are written directly and need no
  # type.create grant: that grant gates the MsgCreateLicenseType handler, which
  # genesis import does not go through.
  jq '.app_state["license"]["license_types"]=[{
    "id": "nodelabs.node",
    "transferrable": false,
    "max_supply": "0",
    "issued_count": "0",
    "active_count": "0",
    "revoked_count": "0"
  }]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # License vote weights, read by the distro tally's license group: each
  # nodelabs.node license weighs 1 and there is no per-holder cap.
  jq '.app_state["license"]["vote_settings"]={
    "weights": [{"license_type_id": "nodelabs.node", "weight": "1"}],
    "max_weight_per_holder": "0"
  }' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Grant the owner issue+revoke over nodelabs.node so the testnet can mint and
  # revoke licenses from genesis without an extra grant-access tx. The scoped
  # grants reference the license type seeded above; both live in this module's
  # genesis, so that reference is checked during validation.
  #
  # type.create is granted module-wide (empty scope) so new license types can be
  # created once the chain is running.
  jq '.app_state["license"]["grants"]=[
    { "grantee": "'"$LICENSES_OWNER"'", "action": "issue",       "scope": "nodelabs.node" },
    { "grantee": "'"$LICENSES_OWNER"'", "action": "revoke",      "scope": "nodelabs.node" },
    { "grantee": "'"$LICENSES_OWNER"'", "action": "type.create", "scope": "" }
  ]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Grant the owner the network module's actions so node types and operator
  # accounts can be created from a fresh testnet. Network grants are
  # module-wide, so every scope is empty.
  jq '.app_state["network"]["grants"]=[
    { "grantee": "'"$LICENSES_OWNER"'", "action": "wallet.create",   "scope": "" },
    { "grantee": "'"$LICENSES_OWNER"'", "action": "nodetype.create", "scope": "" }
  ]' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Distro V2. Configured so each distribution type gets a distribution for
  # every UTC day from the genesis day on, created in the first block after
  # the day ends and opened for voting in the same block: the two settings
  # with no default (challenge_bond, reward_denom), base_decimals, algorithm
  # version 1 and the two types this binary's limit rules cover
  # (app/distro_limits.go), network and staking, each with its type state
  # record, and reward types for each so votes can carry totals (the staking
  # ones are those its reward-type limits name). The emission limits are in
  # the binary, not in genesis; a type's
  # start day must not be before the genesis day or before the rules begin
  # (2025-03-29), and base_decimals must be 18, the decimals the rules are
  # written in: genesis import refuses any other value.
  if [ -n "$GENESIS_TIME" ]; then
    jq --arg t "$GENESIS_TIME" '.genesis_time=$t' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi
  GENESIS_TIME_VALUE=$(jq -r '.genesis_time' "$GENESIS")
  DISTRO_START_DAY=$(jq -r '.genesis_time | sub("\\.[0-9]+"; "") | fromdateiso8601 / 86400 | floor' "$GENESIS")
  jq --arg owner "$LICENSES_OWNER" --arg denom "$DENOM" --arg time "$GENESIS_TIME_VALUE" --argjson start "$DISTRO_START_DAY" '
    def reward_type($id; $type): {
      "id": $id,
      "distribution_type": $type,
      "description": ("Local testnet " + $id + " rewards"),
      "claim_rule": {"kind": "CLAIM_RULE_KIND_NONE"},
      "enabled": true,
      "registered_at": $time
    };
    def distro_type($id): {
      "id": $id,
      "description": ("Local testnet " + $id + " rewards"),
      "start_day": $start,
      "enabled": true,
      "registered_at": $time
    };
    .app_state["distro"]["params"]["owner"] = $owner
    | .app_state["distro"]["params"]["challenge_bond"] = {"denom": $denom, "amount": "1000000000000000000000"}
    | .app_state["distro"]["params"]["reward_denom"] = $denom
    | .app_state["distro"]["emission_settings"]["base_decimals"] = 18
    | .app_state["distro"]["algorithm_versions"] = [{
        "version": 1,
        "change_description": "Local testnet algorithm",
        "precision": 8,
        "activation_day": $start,
        "registered_height": "0",
        "registered_time": $time
      }]
    | .app_state["distro"]["distribution_types"] = [distro_type("network"), distro_type("staking")]
    | .app_state["distro"]["reward_types"] = [
        reward_type("network.node.lite"; "network"),
        reward_type("network.node.trust"; "network"),
        reward_type("staking.delegator"; "staking"),
        reward_type("staking.extended.delegator"; "staking"),
        reward_type("staking.validator"; "staking")
      ]
    | .app_state["distro"]["type_states"] = [
        {"distribution_type": "network", "last_finalized_day": ($start - 1)},
        {"distribution_type": "staking", "last_finalized_day": ($start - 1)}
      ]
  ' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  if [ -n "$DISTRO_VOTING_PERIOD_HOURS" ]; then
    jq --argjson h "$DISTRO_VOTING_PERIOD_HOURS" '.app_state["distro"]["params"]["voting_period_hours"]=$h' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi
  if [ -n "$DISTRO_TALLY_INTERVAL_MINUTES" ]; then
    jq --argjson m "$DISTRO_TALLY_INTERVAL_MINUTES" '.app_state["distro"]["params"]["tally_interval_minutes"]=$m' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi
  if [ -n "$DISTRO_MIN_VOTING_MARGIN_MINUTES" ]; then
    jq --argjson m "$DISTRO_MIN_VOTING_MARGIN_MINUTES" '.app_state["distro"]["params"]["min_voting_margin_minutes"]=$m' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi

  # Block gas limit
  jq '.consensus.params.block.max_gas="10000000"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Shorten gov voting periods for testing
  sed -i.bak 's/"max_deposit_period": "172800s"/"max_deposit_period": "30s"/g' "$GENESIS"
  sed -i.bak 's/"voting_period": "172800s"/"voting_period": "30s"/g' "$GENESIS"
  sed -i.bak 's/"expedited_voting_period": "86400s"/"expedited_voting_period": "15s"/g' "$GENESIS"

  # ---------- Fund accounts ----------
  echo "==> Funding genesis accounts..."
  FUND_AMOUNT="100000000000000000000000000${DENOM}"
  $BINARY genesis add-genesis-account "$VAL_KEY" "$FUND_AMOUNT" --keyring-backend "$KEYRING" --home "$CHAINDIR"
  $BINARY genesis add-genesis-account dev0 "1000000000000000000000${DENOM}" --keyring-backend "$KEYRING" --home "$CHAINDIR"
  $BINARY genesis add-genesis-account dev1 "1000000000000000000000${DENOM}" --keyring-backend "$KEYRING" --home "$CHAINDIR"

  # ---------- CometBFT config tweaks ----------
  echo "==> Tuning CometBFT config for fast blocks..."
  sed -i.bak 's/timeout_propose = "3s"/timeout_propose = "2s"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_propose_delta = "500ms"/timeout_propose_delta = "200ms"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_prevote = "1s"/timeout_prevote = "500ms"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_prevote_delta = "500ms"/timeout_prevote_delta = "200ms"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_precommit = "1s"/timeout_precommit = "500ms"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_precommit_delta = "500ms"/timeout_precommit_delta = "200ms"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_commit = "5s"/timeout_commit = "1s"/g' "$CONFIG_TOML"
  sed -i.bak 's/timeout_broadcast_tx_commit = "10s"/timeout_broadcast_tx_commit = "5s"/g' "$CONFIG_TOML"

  # Enable prometheus
  sed -i.bak 's/prometheus = false/prometheus = true/' "$CONFIG_TOML"

  # Set EVM chain ID in app.toml
  sed -i.bak "s/evm-chain-id = .*/evm-chain-id = ${EVM_CHAINID}/" "$APP_TOML"

  # Enable APIs and Swagger
  sed -i.bak 's/prometheus-retention-time  = "0"/prometheus-retention-time  = "1000000000000"/g' "$APP_TOML"
  sed -i.bak 's/enabled = false/enabled = true/g' "$APP_TOML"
  sed -i.bak 's/enable = false/enable = true/g' "$APP_TOML"
  sed -i.bak 's/swagger = false/swagger = true/g' "$APP_TOML"

  # Clean up .bak files from sed
  find "$CHAINDIR" -name "*.bak" -delete

  # ---------- Create gentx & finalize ----------
  echo "==> Creating gentx..."
  $BINARY genesis gentx "$VAL_KEY" "1000000000000000000000${DENOM}" \
    --gas-prices "${BASEFEE}${DENOM}" \
    --keyring-backend "$KEYRING" \
    --chain-id "$CHAINID" \
    --home "$CHAINDIR"

  echo "==> Collecting gentxs..."
  $BINARY genesis collect-gentxs --home "$CHAINDIR"

  echo "==> Validating genesis..."
  $BINARY genesis validate-genesis --home "$CHAINDIR"
fi

# ---------- Start ----------
echo ""
echo "============================================"
echo "  Starting nodelabsd testnet"
echo "  Cosmos Chain ID:  $CHAINID"
echo "  EVM Chain ID:     $EVM_CHAINID"
echo "  Bech32 prefix:    $BECH32_PREFIX"
echo "  RPC:        http://localhost:26657"
echo "  REST API:   http://localhost:1317"
echo "  gRPC:       localhost:9090"
echo "  EVM RPC:    http://localhost:8545"
echo "============================================"
echo ""

$BINARY start \
  --pruning nothing \
  --log_level "$LOGLEVEL" \
  --minimum-gas-prices "0${DENOM}" \
  --evm.min-tip=0 \
  --home "$CHAINDIR" \
  --json-rpc.api eth,txpool,personal,net,debug,web3 \
  --chain-id "$CHAINID"
