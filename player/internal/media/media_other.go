//go:build !darwin

package media

// ! System is nil: only macOS has media controls this package knows.
func System() Center { return nil }

// ! Main runs run.
func Main(run func() error) error { return run() }
