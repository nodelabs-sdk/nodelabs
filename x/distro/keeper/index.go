package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistributionIndexes are the Distributions indexes.
type DistributionIndexes struct {
	// ByStatus is the (type, status, day) index (DV2.R71): the earliest
	// distribution of a type in a status is the first key under the
	// (type, status) prefix, one read.
	ByStatus StatusIndex
}

// IndexesList implements collections.Indexes.
func (i DistributionIndexes) IndexesList() []collections.Index[collections.Pair[string, uint32], types.Distribution] {
	return []collections.Index[collections.Pair[string, uint32], types.Distribution]{i.ByStatus}
}

// StatusIndex keeps one key (type, status, day) per distribution. It is a
// KeySet of that exact key rather than the SDK's indexes.Multi, whose
// key set cannot be paginated with the SDK's query helpers; the IndexedMap
// still keeps it in step with every write.
type StatusIndex struct {
	Keys collections.KeySet[collections.Triple[string, int32, uint32]]
}

func newDistributionIndexes(sb *collections.SchemaBuilder) DistributionIndexes {
	return DistributionIndexes{ByStatus: StatusIndex{Keys: collections.NewKeySet(sb, types.DistributionsByStatusPrefix,
		"distributions_by_status",
		collections.TripleKeyCodec(collections.StringKey, collections.Int32Key, collections.Uint32Key),
		collections.WithKeySetSecondaryIndex())}}
}

// statusKey is the index key of the distribution stored under pk.
func statusKey(pk collections.Pair[string, uint32], status types.DistributionStatus) collections.Triple[string, int32, uint32] {
	return collections.Join3(pk.K1(), int32(status), pk.K2())
}

// Reference implements collections.Index: it replaces the old value's key,
// if there was one, with the new value's. The keys are built from the primary
// key, so only a change of status moves one.
func (i StatusIndex) Reference(ctx context.Context, pk collections.Pair[string, uint32], v types.Distribution, lazyOld func() (types.Distribution, error)) error {
	old, err := lazyOld()
	switch {
	case err == nil && old.Status == v.Status:
		return nil
	case err == nil:
		if err := i.Keys.Remove(ctx, statusKey(pk, old.Status)); err != nil {
			return err
		}
	case !errors.Is(err, collections.ErrNotFound):
		return err
	}
	return i.Keys.Set(ctx, statusKey(pk, v.Status))
}

// Unreference implements collections.Index.
func (i StatusIndex) Unreference(ctx context.Context, pk collections.Pair[string, uint32], getValue func() (types.Distribution, error)) error {
	v, err := getValue()
	if err != nil {
		return err
	}
	return i.Keys.Remove(ctx, statusKey(pk, v.Status))
}
