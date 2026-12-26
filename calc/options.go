// SPDX-License-Identifier: GPL-3.0-or-later

package calc

import "errors"

// Engine limits. They are part of the CLI and C ABI contract.
const (
	DefaultPrecision = 32
	MinPrecision     = 1
	MaxPrecision     = 4096

	DefaultTimeoutMS = 2000
	MinTimeoutMS     = 1
	MaxTimeoutMS     = 60000

	DefaultBase = 10
	MinBase     = 2
	MaxBase     = 36

	MaxBits = 4096
)

// FractionMode controls rational vs decimal display. Numeric values match
// calc_shim.h.
type FractionMode int32

const (
	// FractionAuto prints a fraction only when needed for an exact result
	// (1/3 stays "1/3"; 2/4 becomes "0.5").
	FractionAuto FractionMode = 0
	// FractionDecimal always uses decimal notation (1/3 becomes an
	// approximate decimal).
	FractionDecimal FractionMode = 1
	// FractionRational always uses fractional notation (0.1+0.2 becomes
	// "3/10").
	FractionRational FractionMode = 2
)

// AngleMode sets the default unit for trigonometric functions. Numeric values
// match calc_shim.h.
type AngleMode int32

const (
	AngleRadians  AngleMode = 0
	AngleDegrees  AngleMode = 1
	AngleGradians AngleMode = 2
)

// Options are the per-evaluation settings. Base affects output formatting
// only; input numbers use ordinary decimal notation plus 0x/0b/0o prefixes.
type Options struct {
	Precision int
	TimeoutMS int
	Base      int
	Bits      int
	Fraction  FractionMode
	Angle     AngleMode
	Exact     bool
}

// DefaultOptions returns the deterministic defaults used by the CLI.
func DefaultOptions() Options {
	return Options{
		Precision: DefaultPrecision,
		TimeoutMS: DefaultTimeoutMS,
		Base:      DefaultBase,
		Bits:      0,
		Fraction:  FractionAuto,
		Angle:     AngleRadians,
		Exact:     false,
	}
}

// Validation errors. Returned as package-level values to keep Eval
// allocation-free.
var (
	ErrInvalidPrecision = errors.New("precision must be between 1 and 4096")
	ErrInvalidTimeout   = errors.New("timeout-ms must be between 1 and 60000")
	ErrInvalidBase      = errors.New("base must be between 2 and 36")
	ErrInvalidBits      = errors.New("bits must be 0 (auto) or between 1 and 4096")
	ErrInvalidFraction  = errors.New("fraction must be auto, decimal, or rational")
	ErrInvalidAngle     = errors.New("angle must be rad, deg, or grad")
)

// Validate checks every option range without allocating.
func (o Options) Validate() error {
	if !validRange(o.Precision, MinPrecision, MaxPrecision) {
		return ErrInvalidPrecision
	}
	if !validRange(o.TimeoutMS, MinTimeoutMS, MaxTimeoutMS) {
		return ErrInvalidTimeout
	}
	if !validRange(o.Base, MinBase, MaxBase) {
		return ErrInvalidBase
	}
	if !validRange(o.Bits, 0, MaxBits) {
		return ErrInvalidBits
	}
	if !validRange(int(o.Fraction), int(FractionAuto), int(FractionRational)) {
		return ErrInvalidFraction
	}
	if !validRange(int(o.Angle), int(AngleRadians), int(AngleGradians)) {
		return ErrInvalidAngle
	}
	return nil
}

func validRange(v, lo, hi int) bool {
	return v >= lo && v <= hi
}

// ParseFraction maps a CLI/JSON string to a FractionMode.
func ParseFraction(s string) (FractionMode, bool) {
	switch s {
	case "auto":
		return FractionAuto, true
	case "decimal":
		return FractionDecimal, true
	case "rational":
		return FractionRational, true
	default:
		return FractionAuto, false
	}
}

// String returns the CLI/JSON spelling of a FractionMode.
func (f FractionMode) String() string {
	switch f {
	case FractionAuto:
		return "auto"
	case FractionDecimal:
		return "decimal"
	case FractionRational:
		return "rational"
	default:
		return "unknown"
	}
}

// ParseAngle maps a CLI/JSON string to an AngleMode.
func ParseAngle(s string) (AngleMode, bool) {
	switch s {
	case "rad":
		return AngleRadians, true
	case "deg":
		return AngleDegrees, true
	case "grad":
		return AngleGradians, true
	default:
		return AngleRadians, false
	}
}

// String returns the CLI/JSON spelling of an AngleMode.
func (a AngleMode) String() string {
	switch a {
	case AngleRadians:
		return "rad"
	case AngleDegrees:
		return "deg"
	case AngleGradians:
		return "grad"
	default:
		return "unknown"
	}
}
