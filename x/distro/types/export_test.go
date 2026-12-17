package types

import "time"

// Test access to the parameter ranges.

// ParamUint is a uint32 parameter's name, range and getter.
type ParamUint = uintRange[Params]

// ParamDuration is a duration parameter's name, range and getter.
type ParamDuration = durationRange[Params]

// ParamUints returns the uint32 parameters.
func ParamUints() []ParamUint { return paramUints }

// ParamDurations returns the duration parameters.
func ParamDurations() []ParamDuration { return paramDurations }

// Name, Min, Max and Get expose a range's fields.
func (r uintRange[T]) Name() string              { return r.name }
func (r uintRange[T]) Min() uint32               { return r.min }
func (r uintRange[T]) Max() uint32               { return r.max }
func (r uintRange[T]) Get(v T) uint32            { return r.get(v) }
func (r durationRange[T]) Name() string          { return r.name }
func (r durationRange[T]) Min() time.Duration    { return r.min }
func (r durationRange[T]) Max() time.Duration    { return r.max }
func (r durationRange[T]) Get(v T) time.Duration { return r.get(v) }
