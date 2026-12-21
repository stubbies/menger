package diagnostics

import "errors"

type Code string

const (
	Usage      Code = "usage"
	Invalid    Code = "invalid_config"
	Permission Code = "permission"
	Storage    Code = "storage"
	Internal   Code = "internal"
	Execution  Code = "execution"
	Uncertain  Code = "uncertain"
)

type failure struct {
	code  Code
	cause error
}

func (e *failure) Error() string { return string(e.code) }

func (e *failure) Unwrap() error { return e.cause }

func New(code Code, cause error) error {
	switch code {
	case Usage, Invalid, Permission, Storage, Execution, Uncertain:
	default:
		code = Internal
	}
	return &failure{code, cause}
}

func Classify(err error) (Code, int) {
	if err == nil {
		return "", 0
	}
	var f *failure
	if !errors.As(err, &f) {
		return Internal, 1
	}
	if f.code == Usage || f.code == Invalid {
		return f.code, 2
	}
	return f.code, 1
}
