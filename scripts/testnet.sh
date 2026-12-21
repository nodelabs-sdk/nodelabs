#!/bin/bash

# Single-node local testnet for nodelabsd.
# Usage: ./scripts/testnet.sh [-y]
#   -y   Overwrite existing chain data without prompt
#
# Environment:
#   GENESIS_TIME  Optional RFC 3339 UTC time ending in Z, e.g.
#                 2026-12-07T23:59:50Z, for the chain's genesis and so its
#                 first block. Unset, it is now. Its UTC date must not be
#                 after the distro start date compiled into the binary: a
#                 genesis with no snapshots cannot start a type whose first
#                 date has already ended, so the module refuses it. A date before
#                 the start date is accepted, and the types then have no
#                 distribution until it. A time before the last midnight
#                 makes the second block cross it, and the distro module
#                 then records those days, creates their distributions and
#                 opens them for voting at once, as after a halt, instead of
#                 at the next real midnight UTC.
#   DISTRO_START_DATE
#                 Optional YYYY-MM-DD, the first date of the distro types.
#                 It is code (app.DistroStartDate), compiled into the binary
#                 by `make install DISTRO_START_DATE=...`, so it must be the
#                 binary's date: the script reads that from the binary's
#                 build settings (`go version -m`, the linker flag), or,
#                 when it was built without the flag, from
#                 app/distro_types.go in this repository, and refuses any
#                 other.
#
#                 `make sh-testnet` reads the time once, builds and installs
#                 the binary with its UTC date and passes both here, so the
#                 types' first date is the genesis date whatever the day,
#                 and a run near midnight cannot build for one date and make
#                 its genesis on the next. It passes on GENESIS_TIME and
#                 DISTRO_START_DATE when they are set.
#   DISTRO_VOTING_PERIOD_HOURS, DISTRO_TALLY_INTERVAL_MINUTES
#                 Optional distro voting period (params approval.
#                 voting_period, 1-720 hours, default 72) and tally interval
#                 (approval.tally_interval, 1-1440 minutes, default 60).
#                 With 1 and 10 and a GENESIS_TIME days back (make
#                 sh-testnet GENESIS_TIME=...), the past days'
#                 distributions are tallied from their opening and every ten
#                 minutes after, so a date can be voted to approval within
#                 the hour. The voting-period tolerance, once the margin
#                 DISTRO_MIN_VOTING_MARGIN_MINUTES set, is now config
#                 compiled into the binary (approval.voting_period_tolerance,
#                 default 10 minutes) and cannot be set here; the variable
#                 is refused.
#   LICENSES_OWNER
#                 Optional bech32 address made the owner of the license,
#                 network and distro modules at genesis, and given the
#                 genesis grants. Unset, it is the `validator` key this
#                 script adds to the test keyring, so a fresh testnet can
#                 send every owner and granted transaction with
#                 `--from validator`. Set it to use another account; the
#                 script neither funds that account nor holds its key.
#
# Tallies (distro stage 4) count license weight and validator power. The
# license weights are the app's code (app.DistroConfig): each nodelabs.node
# license weighs 1. An
# operator votes through a voting agent, one of its active nodes, so a
# validator votes only once its operator account holds a license, has
# activated a node and has authorized it (MsgAuthorizeVotingAgent).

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
# Bech32 address set as the owner of the x/license, x/network and x/distro
# modules at genesis. The owner is the only signer allowed to grant and revoke
# access within a module, or to hand it over. Left empty here, it becomes the
# validator key's address once that key is in the keyring (see below), so the
# owner's key is one this script holds and funds.
LICENSES_OWNER="${LICENSES_OWNER:-}"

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

# Checked before any chain data is removed.
if [ -n "$DISTRO_START_DATE" ] && ! [[ "$DISTRO_START_DATE" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
  echo >&2 "DISTRO_START_DATE must be a date, YYYY-MM-DD; got '$DISTRO_START_DATE'."
  exit 1
fi
if [ -n "$GENESIS_TIME" ] && ! [[ "$GENESIS_TIME" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?Z$ ]]; then
  echo >&2 "GENESIS_TIME must be an RFC 3339 time in UTC, e.g. 2026-12-07T23:59:50Z; got '$GENESIS_TIME'."
  exit 1
fi
if [ -n "$DISTRO_MIN_VOTING_MARGIN_MINUTES" ]; then
  echo >&2 "DISTRO_MIN_VOTING_MARGIN_MINUTES is no longer a parameter: the voting-period tolerance is config compiled into the binary."
  exit 1
fi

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

  # ---------- Module owner ----------
  # The validator key, unless the environment names another account.
  if [[ -z "$LICENSES_OWNER" ]]; then
    LICENSES_OWNER="$($BINARY keys show "$VAL_KEY" -a --keyring-backend "$KEYRING" --home "$CHAINDIR")"
    echo "==> Module owner: $LICENSES_OWNER (the $VAL_KEY key)"
  else
    echo "==> Module owner: $LICENSES_OWNER (from LICENSES_OWNER; not funded, key not held here)"
  fi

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

  # The distro tally's license group weighs each nodelabs.node license at 1,
  # with no per-holder cap: that is the app's code (DistroConfig), not
  # genesis.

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

  # Distro V2. The algorithms (algorithm 1 lists network and staking, with
  # their reward types, and takes effect on the start date, the types' first
  # date), the reward denom, and the emission schedule, limit rules and
  # summary check (app/distro_limits.go) are code in the binary
  # (app/distro_types.go); `init` wrote the module's
  # default distro genesis, which holds nothing about emission. The binary's
  # start date is read from its build settings: the linker flag `make
  # install DISTRO_START_DATE=...` sets, or, with none, the default in
  # app/distro_types.go. This sets the owner and the challenge bond (unset
  # by default) and checks the genesis time against the start date. Each
  # type gets a distribution for every UTC day from the start date on,
  # created in the first block after the day ends and opened for voting in
  # the same block.
  REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
  BINARY_PATH="$(command -v "$BINARY")"
  if ! command -v go >/dev/null 2>&1 || ! BUILD_INFO=$(go version -m "$BINARY_PATH" 2>/dev/null); then
    echo >&2 "Cannot read the build settings of $BINARY ($BINARY_PATH) with \`go version -m\`, so its distro start date is unknown: install Go and build it from this repository (make install)."
    exit 1
  fi
  BINARY_START_DATE=$(printf '%s\n' "$BUILD_INFO" | grep -o 'app\.DistroStartDate=[0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}' | head -n 1 | cut -d= -f2)
  if [ -z "$BINARY_START_DATE" ]; then
    BINARY_START_DATE=$(grep -o '^var DistroStartDate = "[0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}"' "$REPO_DIR/app/distro_types.go" | grep -o '[0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}')
  fi
  if [ -z "$BINARY_START_DATE" ]; then
    echo >&2 "The distro start date of $BINARY ($BINARY_PATH) is unknown: build it from this repository (make install)."
    exit 1
  fi
  if [ -n "$DISTRO_START_DATE" ] && [ "$DISTRO_START_DATE" != "$BINARY_START_DATE" ]; then
    echo >&2 "DISTRO_START_DATE is $DISTRO_START_DATE, but $BINARY ($(command -v "$BINARY")) was built with distro start date $BINARY_START_DATE. Build it with: make install DISTRO_START_DATE=$DISTRO_START_DATE"
    exit 1
  fi
  if [ -n "$GENESIS_TIME" ]; then
    jq --arg t "$GENESIS_TIME" '.genesis_time=$t' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi
  GENESIS_TIME_VALUE=$(jq -r '.genesis_time' "$GENESIS")
  GENESIS_DATE="${GENESIS_TIME_VALUE%%T*}"
  if [[ "$GENESIS_DATE" > "$BINARY_START_DATE" ]]; then
    echo >&2 "Genesis time $GENESIS_TIME_VALUE is after $BINARY_START_DATE, the distro start date compiled into $BINARY. A genesis with no snapshots cannot start a distro type whose first date has already ended: no snapshot was recorded for its dates, so the module refuses it. Use a GENESIS_TIME on $BINARY_START_DATE or earlier, or build for the genesis date: make install DISTRO_START_DATE=$GENESIS_DATE (make sh-testnet does both)."
    exit 1
  fi
  if [[ "$GENESIS_DATE" < "$BINARY_START_DATE" ]]; then
    echo "Note: the distro types start on $BINARY_START_DATE, after the genesis date $GENESIS_DATE; they have no distribution before it."
  fi
  echo "Distro start date $BINARY_START_DATE, genesis time $GENESIS_TIME_VALUE."
  jq --arg owner "$LICENSES_OWNER" --arg denom "$DENOM" '
    .app_state["distro"]["params"]["owner"] = $owner
    | .app_state["distro"]["params"]["challenges"]["bond"] = {"denom": $denom, "amount": "1000000000000000000000"}
  ' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Grant the owner every distro action, so a fresh testnet can review and
  # rule on challenges, extend a challenge period, pause, resume and reset a
  # type's dates, and add and remove trusted operators without a
  # grant-access tx first. The scoped actions are granted for each
  # distribution type the binary defines (app/distro_types.go: network and
  # staking); the trusted-members actions are module-wide, so their scope is
  # empty. Wallet holds are a network's own code, not the module's.
  jq --arg owner "$LICENSES_OWNER" '
    .app_state["distro"]["grants"] = (
      [ ("network", "staking") as $type
        | ("distribution.pause", "distribution.resume", "distribution.reset",
           "distribution.votes.raise_limit", "challenge.review", "challenge.uphold",
           "challenge.reject", "challenge.close", "challenge.extend") as $action
        | { grantee: $owner, action: $action, scope: $type } ]
      + [ ("trusted.operators.add", "trusted.operators.remove") as $action
        | { grantee: $owner, action: $action, scope: "" } ]
    )
  ' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  if [ -n "$DISTRO_VOTING_PERIOD_HOURS" ]; then
    jq --arg d "$((DISTRO_VOTING_PERIOD_HOURS * 3600))s" '.app_state["distro"]["params"]["approval"]["voting_period"]=$d' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi
  if [ -n "$DISTRO_TALLY_INTERVAL_MINUTES" ]; then
    jq --arg d "$((DISTRO_TALLY_INTERVAL_MINUTES * 60))s" '.app_state["distro"]["params"]["approval"]["tally_interval"]=$d' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"
  fi

  # Block gas limit
  jq '.consensus.params.block.max_gas="10000000"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # Shorten gov voting periods for testing. Set on gov's params alone: a
  # text replacement over the whole genesis would also change any other
  # module's period that happens to have the same value, such as distro's
  # approval.voting_period.
  jq '.app_state.gov.params.max_deposit_period = "30s"
    | .app_state.gov.params.voting_period = "30s"
    | .app_state.gov.params.expedited_voting_period = "15s"' "$GENESIS" > "$TMP_GENESIS" && mv "$TMP_GENESIS" "$GENESIS"

  # ---------- Fund accounts ----------
  # The reward coin is the chain's coin, and every claim checks that its
  # whole supply stays within the emission schedule's total through
  # yesterday (app/distro_limits.go: 10,500,000 tokens in the four years
  # from 2025-03-29, about 7,187 a day). The genesis supply, 1,002,000
  # tokens, is within it from mid-August 2025 on, so claims pay on a chain
  # whose genesis is after that. Funding more would make every claim fail
  # with ErrSupplyExceedsSchedule until the schedule caught up.
  echo "==> Funding genesis accounts..."
  FUND_AMOUNT="1000000000000000000000000${DENOM}"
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
