package runtime

// currentRuntime reports the reused VM the tool holds, or nil. Tests read it
// to assert reuse and drop behavior without reaching into the atomic state.
func (t *CodemodeTool) currentRuntime() *Runtime {
	if vm := t.vm.Load(); vm != nil {
		return vm.rt
	}
	return nil
}
