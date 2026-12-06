package main

func main() {
	ProductionCalled()
	productionUnexported()
	invoke(liveReceiver{})
}

func ProductionCalled() {}

func productionUnexported() {}

func TestOnly() {}

//lint:ignore production-deadcode retained for this fixture
func Ignored() {}

func InlineIgnored() {} //lint:ignore production-deadcode retained for this fixture

func unexported() {}

//lint:ignore production-deadcode retained for this fixture
//lint:ignore U1000 retained for this fixture
func ignoredUnexported() {}

type testOnlyType struct{}

//lint:ignore U1000 retained for this fixture
type ignoredUnexportedType struct{}

var testOnlyVar = 1

const testOnlyConst = 1

type runner interface{ Run() }

func invoke(r runner) { r.Run() }

type liveReceiver struct{}

func (liveReceiver) Run() {}

type testReceiver struct{}

func (testReceiver) Run() {}
