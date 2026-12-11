package types

import "time"

// Test access to the parameter ranges.

// ParamUint is a uint32 parameter's name, range and getter.
type ParamUint = paramUint

// ParamDuration is a duration parameter's name, range and getter.
type ParamDuration = paramDuration

// ParamUints returns the uint32 parameters.
func ParamUints() []ParamUint { return paramUints }

// ParamDurations returns the duration parameters.
func ParamDurations() []ParamDuration { return paramDurations }

// Name, Min, Max and Get expose a range's fields.
func (r ParamUint) Name() string                   { return r.name }
func (r ParamUint) Min() uint32                    { return r.min }
func (r ParamUint) Max() uint32                    { return r.max }
func (r ParamUint) Get(p Params) uint32            { return r.get(p) }
func (r ParamDuration) Name() string               { return r.name }
func (r ParamDuration) Min() time.Duration         { return r.min }
func (r ParamDuration) Max() time.Duration         { return r.max }
func (r ParamDuration) Get(p Params) time.Duration { return r.get(p) }
