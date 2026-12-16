#!/usr/bin/env python3
"""Independent cross-check of the Distro V2 golden vectors (vectors.json).

This is a second implementation of SDK Tree Format version 1, written from
the format's description only: RFC 6962 section 2.1 for the trees and
proofs, and the "SDK Tree Format, version 1" document for the leaves.
It uses nothing but the Python standard library (hashlib), and no code from
the nodelabs repository or from CometBFT, so a vector that both this script
and x/distro/merkle accept was produced the same way by two implementations.

Usage:
    python3 -I crosscheck.py [path/to/vectors.json]

Exit status 0 when every vector matches, 1 otherwise.
"""

import datetime
import hashlib
import json
import os
import sys

WORD = 32
MAX_UINT256 = (1 << 256) - 1


def sha256(*parts):
    h = hashlib.sha256()
    for p in parts:
        h.update(p)
    return h.digest()


# --- 32-byte field encoding (Tree Format section 3) --------------------------

class Rejected(Exception):
    """An input the format does not allow."""


def uint256(n):
    if n < 0 or n > MAX_UINT256:
        raise Rejected("out_of_range")
    return n.to_bytes(WORD, "big")


def leaf_type_word(leaf_type):
    # uint256(leaf_type): byte 31 holds the type, bytes 0 to 30 are zero
    # (D-172). No format version is in the leaf.
    if not 1 <= leaf_type <= 255:
        raise Rejected("out_of_range")
    out = uint256(leaf_type)
    assert out[:31] == b"\x00" * 31 and out[31] == leaf_type
    return out


def address_word(raw):
    # Exactly 20 or 32 bytes. Left-padding is not reversible, so accepting
    # other lengths would let two different addresses share one word.
    if len(raw) not in (20, WORD):
        raise Rejected("invalid_address")
    # A 32-byte address starting with twelve zero bytes would share the word
    # of the 20-byte address that follows them.
    if len(raw) == WORD and raw[:WORD - 20] == b"\x00" * (WORD - 20):
        raise Rejected("invalid_address")
    return b"\x00" * (WORD - len(raw)) + raw


def bytes32_word(raw):
    if len(raw) != WORD:
        raise Rejected("invalid_bytes32")
    return raw


def id_word(s):
    # The chain ID: SHA-256 of UTF-8. It has no length limit, so it is always
    # hashed.
    return sha256(s.encode("utf-8"))


def type_id_word(s):
    # A distribution type ID or reward type ID (FB-4): up to 32 bytes, the
    # UTF-8 string right-padded with zeros to 32; longer, SHA-256 of the UTF-8
    # string, as the reward denomination's long case is (D-146). IDs never
    # contain a zero byte, so the padding is never ambiguous.
    raw = s.encode("utf-8")
    if b"\x00" in raw:
        raise ValueError("a type ID never contains a zero byte")
    if len(raw) <= WORD:
        return raw + b"\x00" * (WORD - len(raw))
    return sha256(raw)


def date_word(s):
    d = datetime.date.fromisoformat(s)
    return uint256((d - datetime.date(1970, 1, 1)).days)


def denom_word(s):
    # The reward denomination (D-146): UTF-8, right-padded with zeros to 32
    # bytes. A longer one is hashed by the Tree format, which the module does
    # not support yet, so it is rejected here.
    raw = s.encode("utf-8")
    if len(raw) > WORD:
        raise Rejected("out_of_range")
    return raw + b"\x00" * (WORD - len(raw))


def encode_field(kind, value):
    if kind == "uint256":
        return uint256(int(value, 10))
    if kind == "leaf_type":
        return leaf_type_word(int(value, 10))
    if kind == "address":
        return address_word(bytes.fromhex(value))
    if kind == "bytes32":
        return bytes32_word(bytes.fromhex(value))
    if kind == "string_id":
        return id_word(value)
    if kind == "type_id":
        return type_id_word(value)
    if kind == "date":
        return date_word(value)
    if kind == "reward_denom":
        return denom_word(value)
    raise ValueError("unknown kind " + kind)


# --- Leaves (Tree Format sections 4 and 5) -----------------------------------

LEAF_REWARD, LEAF_SUMMARY = 1, 2
TREE_FORMAT_VERSION = 1
ATTRIBUTE_KINDS = ("date", "uint256", "address", "bytes32")


def attributes_hash(values_hex):
    # Tree Format 4.1 (D-186): each value hashed on its own, 32 zero bytes
    # for a field with no value (""), the results concatenated and hashed;
    # 32 zero bytes, with nothing hashed, when no field has a value.
    if not any(values_hex):
        return b"\x00" * WORD
    return sha256(b"".join(
        sha256(bytes32_word(bytes.fromhex(v))) if v else b"\x00" * WORD
        for v in values_hex))


def reward_leaf(inp, raw_recipient=False):
    rb = bytes.fromhex(inp["recipient"])
    # A forged-proof attempt may carry a recipient no claim can name (case C:
    # the summary leaf's values); it goes in as the raw word so the proof
    # check, not the address rule, is what rejects it.
    recipient = bytes32_word(rb) if raw_recipient and len(rb) == WORD else address_word(rb)
    fields = [
        leaf_type_word(LEAF_REWARD),
        id_word(inp["chain_id"]),
        type_id_word(inp["distribution_type"]),
        uint256(inp["day"]),
        uint256(inp["index"]),
        recipient,
        type_id_word(inp["reward_type"]),
        uint256(int(inp["amount"], 10)),
        attributes_hash(inp.get("attributes") or []),
    ]
    out = b"".join(fields)
    assert len(out) == 288
    return out


def totals_hash(totals):
    """SHA-256 of one 64-byte pair per reward type, the reward type ID encoded
    as in a leaf (type_id_word: plain up to 32 bytes, SHA-256 above, FB-4) ||
    uint256 amount, concatenated in ascending byte order of the reward type ID
    strings (their UTF-8 bytes); zeros when there are none; a repeated reward
    type is rejected."""
    if not totals:
        return b"\x00" * WORD
    # Python compares bytes objects as unsigned bytes, a prefix first.
    keyed = sorted((t["reward_type"].encode("utf-8"), int(t["amount"], 10)) for t in totals)
    for a, b in zip(keyed, keyed[1:]):
        if a[0] == b[0]:
            raise Rejected("duplicate_reward_type")
    return sha256(b"".join(type_id_word(raw.decode("utf-8")) + uint256(amount) for raw, amount in keyed))


def summary_leaf(inp):
    # The distribution summary leaf, at offsets 0, 32, ..., 352 (D-172,
    # FB-2; no source data hash, FB-5).
    if inp["tree_format_version"] != TREE_FORMAT_VERSION:
        raise Rejected("unsupported_format_version")
    if "source_data_hash" in inp:
        raise Rejected("source_data_hash is not a field of format 1")
    fields = [
        leaf_type_word(LEAF_SUMMARY),                         # 0
        uint256(inp["tree_format_version"]),                  # 32
        id_word(inp["chain_id"]),                             # 64
        type_id_word(inp["distribution_type"]),               # 96
        uint256(inp["day"]),                                  # 128
        uint256(inp["algorithm_version"]),                    # 160
        uint256(inp["snapshot_height"]),                      # 192
        denom_word(inp["reward_denom"]),                      # 224
        uint256(inp["reward_count"]),                         # 256
        uint256(int(inp["reward_total"], 10)),                # 288
        totals_hash(inp.get("reward_type_totals") or []),     # 320
        uint256(inp["summary_leaf_count"]),                   # 352
    ]
    out = b"".join(fields)
    assert len(out) == 384
    return out


# --- RFC 6962 trees and audit paths -------------------------------------------

def leaf_hash(data):
    return sha256(b"\x00", data)


def node_hash(left, right):
    return sha256(b"\x01", left, right)


def split(n):
    # The largest power of two smaller than n (n > 1).
    k = 1
    while k * 2 < n:
        k *= 2
    return k


def mth(leaves):
    """RFC 6962 Merkle Tree Hash."""
    n = len(leaves)
    if n == 0:
        return sha256(b"")
    if n == 1:
        return leaf_hash(leaves[0])
    k = split(n)
    return node_hash(mth(leaves[:k]), mth(leaves[k:]))


def path(m, leaves):
    """RFC 6962 audit path PATH(m, D[n]), from the leaf's sibling upward."""
    n = len(leaves)
    if n <= 1:
        return []
    k = split(n)
    if m < k:
        return path(m, leaves[:k]) + [mth(leaves[k:])]
    return path(m - k, leaves[k:]) + [mth(leaves[:k])]


def root_from_path(index, total, lh, aunts):
    """Recompute the root from a leaf hash and its audit path. The number of
    aunts must be exactly the one (index, total) requires."""
    if total <= 0 or index < 0 or index >= total:
        raise Rejected("bad index or total")
    if total == 1:
        if aunts:
            raise Rejected("too many aunts")
        return lh
    if not aunts:
        raise Rejected("too few aunts")
    k = split(total)
    if index < k:
        return node_hash(root_from_path(index, k, lh, aunts[:-1]), aunts[-1])
    return node_hash(aunts[-1], root_from_path(index - k, total - k, lh, aunts[:-1]))


def join(summary_root, rewards_root):
    return sha256(b"\x02", summary_root, rewards_root)


def verify_reward(rewards_root, reward_count, leaf_input, aunts, raw_recipient=False):
    """A claim's check: position from the leaf's index, total from the stored
    reward count, leaf built from its fields."""
    index = leaf_input["index"]
    if reward_count == 0 or index >= reward_count:
        return False
    try:
        got = root_from_path(index, reward_count, leaf_hash(reward_leaf(leaf_input, raw_recipient)), aunts)
    except Rejected:
        return False
    return got == rewards_root


# --- Checks -------------------------------------------------------------------

class Checker:
    def __init__(self):
        self.failures = []
        self.counts = {}

    def check(self, section, name, ok, detail=""):
        self.counts[section] = self.counts.get(section, 0) + 1
        if not ok:
            self.failures.append("%s: %s %s" % (section, name, detail))


def H(b):
    return b.hex()


def run(v):
    c = Checker()

    for f in v["field_encodings"]:
        try:
            got, err = H(encode_field(f["kind"], f["input"])), ""
        except Rejected as e:
            got, err = "", str(e)
        c.check("field_encodings", f["name"],
                got == f.get("expected", "") and err == f.get("error", ""),
                "got %r/%r" % (got, err))

    for m in v["attributes_hashes"]:
        c.check("attributes_hashes", m["name"], H(attributes_hash(m["values"])) == m["expected"])

    for r in v["reward_leaves"]:
        av = r["input"].get("attribute_values")
        if av is not None:
            try:
                enc = ["" if a["kind"] == "none" else H(encode_field(a["kind"], a["input"])) for a in av]
                ok = all(a["kind"] in ATTRIBUTE_KINDS + ("none",) for a in av) and enc == r["input"]["attributes"]
            except Rejected:
                ok = False
            c.check("reward_leaves", r["name"] + " attribute values", ok)
        leaf = reward_leaf(r["input"])
        c.check("reward_leaves", r["name"],
                H(leaf) == r["expected_leaf"] and H(leaf_hash(leaf)) == r["expected_leaf_hash"])

    for t in v["reward_type_totals_hashes"]:
        try:
            got, err = H(totals_hash(t["totals"])), ""
        except Rejected as e:
            got, err = "", str(e)
        c.check("reward_type_totals_hashes", t["name"],
                got == t.get("expected", "") and err == t.get("error", ""))

    for s in v["summary_leaves"]:
        try:
            leaf = summary_leaf(s["input"])
            ok = H(leaf) == s["expected_leaf"] and H(leaf_hash(leaf)) == s["expected_leaf_hash"] \
                and not s.get("error")
        except Rejected as e:
            ok = s.get("error") == str(e)
        c.check("summary_leaves", s["name"], ok)

    for j in v["joins"]:
        got = join(bytes.fromhex(j["summary_root"]), bytes.fromhex(j["rewards_root"]))
        c.check("joins", j["name"], H(got) == j["expected"])

    for t in v["trees"]:
        leaves = []
        for i, l in enumerate(t["leaves"] or []):
            leaves.append(reward_leaf({
                "chain_id": t["chain_id"], "distribution_type": t["distribution_type"],
                "day": t["day"], "index": i, "recipient": l["recipient"],
                "reward_type": l["reward_type"], "amount": l["amount"], "attributes": [],
            }))
        root = mth(leaves)
        c.check("trees", t["name"] + " root", H(root) == t["expected_root"])
        proofs = t["proofs"] or []
        c.check("trees", t["name"] + " proof count", len(proofs) == len(leaves))
        for p in proofs:
            want = [H(a) for a in path(p["index"], leaves)]
            c.check("trees", "%s proof %d" % (t["name"], p["index"]), want == p["aunts"])
            aunts = [bytes.fromhex(a) for a in p["aunts"]]
            c.check("trees", "%s verify %d" % (t["name"], p["index"]),
                    root_from_path(p["index"], len(leaves), leaf_hash(leaves[p["index"]]), aunts) == root)

    for d in v["distributions"]:
        summary = summary_leaf(d["summary"])
        sleaves = [summary] + [bytes.fromhex(x) for x in d["further_summary_leaves"]]
        c.check("distributions", d["name"] + " summary leaf count",
                d["summary"]["summary_leaf_count"] == len(sleaves))
        sroot = mth(sleaves)
        rleaves = [reward_leaf(r) for r in d["reward_leaves"]]
        rroot = mth(rleaves)
        c.check("distributions", d["name"] + " summary root", H(sroot) == d["expected_summary_root"])
        c.check("distributions", d["name"] + " rewards root", H(rroot) == d["expected_rewards_root"])
        c.check("distributions", d["name"] + " root", H(join(sroot, rroot)) == d["expected_root"])
        c.check("distributions", d["name"] + " summary aunts",
                [H(a) for a in path(0, sleaves)] == d["summary_aunts"])
        # The vote check: summary leaf at position 0 of summary_leaf_count
        # leaves, which counts the summary leaf itself.
        total = d["summary"]["summary_leaf_count"]
        got = root_from_path(0, total, leaf_hash(summary), [bytes.fromhex(a) for a in d["summary_aunts"]])
        c.check("distributions", d["name"] + " vote check",
                H(join(got, rroot)) == d["expected_root"])
        for p in d["reward_proofs"]:
            c.check("distributions", "%s reward proof %d" % (d["name"], p["index"]),
                    [H(a) for a in path(p["index"], rleaves)] == p["aunts"]
                    and verify_reward(rroot, d["summary"]["reward_count"], d["reward_leaves"][p["index"]],
                                      [bytes.fromhex(a) for a in p["aunts"]]))

    for f in v["forged_proofs"]:
        accepted = verify_reward(bytes.fromhex(f["rewards_root"]), f["reward_count"], f["leaf"],
                                 [bytes.fromhex(a) for a in f["aunts"]], raw_recipient=True)
        c.check("forged_proofs", f["name"], accepted == (f["expected"] == "accept"),
                "accepted=%s expected=%s" % (accepted, f["expected"]))

    return c


def main():
    here = os.path.dirname(os.path.abspath(__file__))
    p = sys.argv[1] if len(sys.argv) > 1 else os.path.join(here, "vectors.json")
    with open(p) as fh:
        v = json.load(fh)
    if v.get("format") != "distro-v2-merkle-vectors":
        print("not a distro-v2-merkle-vectors file")
        return 1
    c = run(v)
    for section, n in c.counts.items():
        print("%-28s %4d checks" % (section, n))
    if c.failures:
        print("\nFAILED: %d of %d checks" % (len(c.failures), sum(c.counts.values())))
        for f in c.failures:
            print("  " + f)
        return 1
    print("\nOK: all %d checks match" % sum(c.counts.values()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
