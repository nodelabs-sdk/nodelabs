// Package merkle is the SDK Tree Format, version 1: the tree and leaf format
// every vote and claim is checked against, which the module and the
// Distributor App SDK must reproduce byte for byte.
//
// The package is pure. It imports no keeper, store or Cosmos SDK package and
// takes 32-byte words: turning a chain ID, a registry ID, a bech32 address or
// a YYYY-MM-DD date into a word is the caller's job, with the encodings
// here (HashBytes, TypeIDWord, AddressWord, ...). The one exception is the
// reward-type totals, which take the reward type ID as its string, because
// the totals are sorted by it (RewardTypeTotalsHash). That keeps one set of
// golden vectors (testdata/vectors.json) valid for this package and for the
// SDK.
//
// Format, from the Tree Format document (D-71 to D-73, D-75, D-76, D-146,
// D-172):
//
//   - Hash: SHA-256. Each subtree is an RFC 6962 tree built by CometBFT's
//     crypto/merkle: leaf = SHA-256(0x00 ‖ leaf), inner = SHA-256(0x01 ‖ left
//     ‖ right), split at the largest power of two below n, and an empty tree's
//     root is SHA-256 of the empty string.
//   - Root of a distribution = SHA-256(0x02 ‖ summaryRoot ‖ rewardsRoot).
//   - Every leaf field is 32 bytes, as Solidity abi.encode: integers are
//     uint256 big-endian, addresses are left-padded raw bytes, the chain ID
//     is SHA-256 of the UTF-8 string, a distribution or reward type ID is
//     its UTF-8 bytes right-padded with zeros when it is at most 32 bytes
//     and SHA-256 of them when longer (TypeIDWord, FB-4), and the reward
//     denomination is its UTF-8 bytes right-padded with zeros (at most 32
//     bytes; DenomWord).
//   - Every leaf's first field is its leaf type alone, uint256(leaf_type):
//     byte 31 holds the type, bytes 0 to 30 are zero (LeafTypeWord).
//   - Reward leaf: 9 fields, 288 bytes, leaf type 1. Distribution summary
//     leaf: 12 fields, 384 bytes, leaf type 2, whose second field is the SDK
//     Tree Format version of the whole tree (SummaryLeaf.Encode gives the
//     offsets). No other leaf carries the version. Type 3 is a commitment,
//     a further summary leaf the module only counts; types 4 and above are
//     reserved.
//
// Which version a date uses is set by each network's code, not by this
// package (D-173). SupportedFormatVersions lists the versions this code
// supports, now version 1 only. A version not in it fails the votes and
// claims that need it; it never stops a node from starting (D-151).
//
// The package only verifies. Nothing in consensus builds a tree; the builders
// that tests and tools need are in the merkletest subpackage.
//
// Verification never trusts the proof for its position or tree size. The
// position of a reward leaf is the leaf's own index field and the size is the
// count the caller stored at approval (forged-proof cases B and E); the
// distribution summary leaf is always at position 0 of a subtree of
// summary_leaf_count leaves, the leaf itself included.
package merkle
