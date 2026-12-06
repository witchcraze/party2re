package main

func main() {
	ProductionCalled()
	invoke(liveReceiver{})
}

func ProductionCalled() {}

func TestOnly() {}

//lint:ignore production-deadcode retained for this fixture
func Ignored() {}

func InlineIgnored() {} //lint:ignore production-deadcode retained for this fixture

func unexported() {}

type runner interface{ Run() }

func invoke(r runner) { r.Run() }

type liveReceiver struct{}

func (liveReceiver) Run() {}

type testReceiver struct{}

func (testReceiver) Run() {}
