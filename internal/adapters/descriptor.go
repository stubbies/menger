package adapters

import "github.com/stubbies/menger/internal/contracts"

type Capability uint8

const (
	Duration Capability = 1 << iota
	Tokens
	Cancel
)

type Set uint8

func (s Set) Supports(c Capability) bool {
	switch c {
	case Duration, Tokens, Cancel:
		return s&Set(c) != 0
	}
	return false
}

// Descriptor is a value snapshot. Capabilities grant no permissions and
// unavailable measurements remain unknown.
type Descriptor struct {
	Component            contracts.Component
	Observed, Controlled Set
}
type Adapter interface{ Describe() Descriptor }
