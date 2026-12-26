//go:build !darwin

package latency

import "errors"

// ! System reads nothing off macOS, so the offset there is zero.
func System() Reader { return system{} }

type system struct{}

func (system) Read() (Parts, error) { return Parts{}, errors.ErrUnsupported }

// ! Changes never receives: there is nothing to read again.
func (system) Changes() <-chan struct{} { return make(chan struct{}) }
