package wazevo

// SetTerminationCheckFuel sets terminationCheckFuel for tests and returns a
// function restoring the previous value. Tests calling it must not run in
// parallel with other tests executing Wasm.
func SetTerminationCheckFuel(fuel int64) (restore func()) {
	prev := terminationCheckFuel
	terminationCheckFuel = fuel
	return func() { terminationCheckFuel = prev }
}
