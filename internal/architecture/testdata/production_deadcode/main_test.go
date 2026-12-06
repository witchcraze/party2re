package main

import "testing"

func TestOnlyCaller(t *testing.T) {
	TestOnly()
	testReceiver{}.Run()
	unexported()
	var _ testOnlyType
	_ = testOnlyVar
	_ = testOnlyConst
	_ = fileIgnoredVar
	fileIgnoredFunc()
}
