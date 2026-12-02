// Package merkle is the tree and leaf format of Distro V2 (DV2.F22): the bytes
// every vote and claim is checked against, which the module and the
// Distributor App SDK must reproduce byte for byte.
//
// The package is pure. It imports no keeper, store or Cosmos SDK package and
// takes 32-byte words, never strings: turning a chain ID, a registry ID, a
// bech32 address or a YYYY-MM-DD date into a word is the caller's job. That
// keeps one set of golden vectors (testdata/vectors.json) valid for this
// package and for the SDK.
//
// Format, from the Specification reference §13 and DV2.R246–R253:
//
//   - Hash: SHA-256. Each subtree is an RFC 6962 tree built by CometBFT's
//     crypto/merkle: leaf = SHA-256(0x00 ‖ leaf), inner = SHA-256(0x01 ‖ left
//     ‖ right), split at the largest power of two below n, and an empty tree's
//     root is SHA-256 of the empty string.
//   - Root of a distribution = SHA-256(0x02 ‖ summaryRoot ‖ rewardsRoot).
//   - Every leaf field is 32 bytes, as Solidity abi.encode: integers are
//     uint256 big-endian, addresses are left-padded raw bytes, IDs are
//     SHA-256 of the UTF-8 string.
//   - Reward leaf: 9 fields, 288 bytes, leaf type 1. Main summary leaf: 11
//     fields, 352 bytes, leaf type 2. Format version 1. Types 3 and above are
//     reserved.
//
// The package only verifies. Nothing in consensus builds a tree; the builders
// that tests and tools need are in the merkletest subpackage.
//
// Verification never trusts the proof for its position or tree size. The
// position of a reward leaf is the leaf's own index field and the size is the
// count the caller stored at approval (S-17 cases B and E); the summary leaf
// is always at position 0 of a subtree of 1 + extra_leaf_count leaves.
package merkle
