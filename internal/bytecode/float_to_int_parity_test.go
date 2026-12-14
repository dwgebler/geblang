package bytecode_test

import "testing"

func TestParityFloatToInt_LargeAndNonFinite_TruncateExactlyOrThrow(t *testing.T) {
	// Arrange
	source := `import io;
import math;

class Gauge {
    float reading;
    func Gauge(float reading) {
        this.reading = reading;
    }
    func whole(): int {
        return this.reading as int;
    }
}

func conv(float f): int {
    return f.toInt();
}

io.println("${1e30f.toInt()} ${(-1e30f) as int} ${conv(1e19f) + 1}");
io.println("${2.9f.toInt()} ${(-2.9f) as int} ${9.2233720368547758e18f.toInt()}");
io.println("${math.floor(1e20f)} ${math.ceil(-1e20f)} ${math.round(1e20f)} ${Gauge(1e25f).whole()}");
let convert = conv;
io.println(convert(4.5f));
for (float bad in [0.0f / 0.0f, 1.0f / 0.0f, -1.0f / 0.0f]) {
    try {
        io.println(bad as int);
    } catch (ValueError e) {
        io.println("ValueError: ${e.message}");
    }
}
try {
    math.floor(0.0f / 0.0f);
} catch (ValueError e) {
    io.println("floor: ${e.message}");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "1000000000000000019884624838656 -1000000000000000019884624838656 10000000000000000001\n" +
		"2 -2 9223372036854775808\n" +
		"100000000000000000000 -100000000000000000000 100000000000000000000 10000000000000000905969664\n" +
		"4\n" +
		"ValueError: cannot convert NaN to int\nValueError: cannot convert infinity to int\nValueError: cannot convert infinity to int\n" +
		"floor: cannot convert NaN to int\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
