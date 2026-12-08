package owner

// SetValidateOnly makes the plan check send validate_only for every RPC if on
// is true. The test cleanup sets the default again.
func SetValidateOnly(t interface{ Cleanup(func()) }, on bool) {
	validateOnlyEnabled = func(string) bool { return on }
	t.Cleanup(func() { validateOnlyEnabled = nil })
}

// PathMapper is pathMapper for tests.
var PathMapper = pathMapper
