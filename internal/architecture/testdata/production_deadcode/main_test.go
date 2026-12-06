package main

import "testing"

func TestOnlyCaller(t *testing.T) {
	TestOnly()
	testReceiver{}.Run()
	unexported()
}
