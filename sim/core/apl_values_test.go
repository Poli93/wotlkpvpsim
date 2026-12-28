package core

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

func TestValueConst(t *testing.T) {
	sim := &Simulation{}
	unit := &Unit{}
	rot := &APLRotation{
		unit: unit,
	}

	stringVal := rot.newValueConst(&proto.APLValueConst{Val: "test str"})
	if stringVal.GetString(sim) != "test str" {
		t.Fatalf("Unexpected string value %s", stringVal.GetString(sim))
	}

	intVal := rot.newValueConst(&proto.APLValueConst{Val: "10"})
	if intVal.GetInt(sim) != 10 {
		t.Fatalf("Unexpected int value %d", intVal.GetInt(sim))
	}

	floatVal := rot.newValueConst(&proto.APLValueConst{Val: "10.123"})
	if floatVal.GetFloat(sim) != 10.123 {
		t.Fatalf("Unexpected float value %f", floatVal.GetFloat(sim))
	}

	durVal := rot.newValueConst(&proto.APLValueConst{Val: "10.123s"})
	if durVal.GetDuration(sim) != time.Millisecond*10123 {
		t.Fatalf("Unexpected duration value %s", durVal.GetDuration(sim))
	}

	coercedDurVal := rot.coerceTo(floatVal, proto.APLValueType_ValueTypeDuration)
	if _, ok := coercedDurVal.(*APLValueConst); !ok {
		t.Fatalf("Failed to skip coerce wrapper for duration value")
	}
	if coercedDurVal.GetDuration(sim) != time.Millisecond*10123 {
		t.Fatalf("Unexpected coerced duration value %s", coercedDurVal.GetDuration(sim))
	}
}

// Fractions must count when they multiply or divide a duration, and whole numbers must stay exact.
func TestValueMathDuration(t *testing.T) {
	sim := SetupFakeSim()
	rot := &APLRotation{unit: &sim.Raid.Parties[0].Players[0].(*FakeAgent).Unit}
	constVal := func(val string) *proto.APLValue {
		return &proto.APLValue{Value: &proto.APLValue_Const{Const: &proto.APLValueConst{Val: val}}}
	}

	const mul, div = proto.APLValueMath_OpMul, proto.APLValueMath_OpDiv
	for _, test := range []struct {
		lhs, rhs string
		op       proto.APLValueMath_MathOperator
		expected time.Duration
	}{
		{"3s", "0.5", mul, time.Millisecond * 1500},
		{"3s", "1.5", mul, time.Millisecond * 4500},
		{"3s", "50%", mul, time.Millisecond * 1500},
		{"0.5", "3s", mul, time.Millisecond * 1500},
		{"3s", "0.5", div, time.Second * 6},
		{"3s", "1.5", div, time.Second * 2},
		{"3s", "0.0", div, NeverExpires},
		// Whole numbers, also when written as a fraction.
		{"1.234567891s", "2", mul, 2469135782},
		{"1.234567891s", "2.0", mul, 2469135782},
		{"1.234567891s", "5", div, 246913578},
		{"1.234567891s", "5.0", div, 246913578},
		{"3s", "0", mul, 0},
	} {
		value := rot.newValueMath(&proto.APLValueMath{Op: test.op, Lhs: constVal(test.lhs), Rhs: constVal(test.rhs)})
		if got := rot.coerceTo(value, proto.APLValueType_ValueTypeDuration).GetDuration(sim); got != test.expected {
			t.Errorf("%s %s %s: expected %s but was %s", test.lhs, test.op, test.rhs, test.expected, got)
		}
	}
}
