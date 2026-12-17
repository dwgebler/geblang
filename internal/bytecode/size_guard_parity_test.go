package bytecode_test

import "testing"

const sizeGuardPrelude = `import io;
int big = 9223372036854775807;
int small = -9223372036854775807 - 1;
func show(callable action): void {
    try {
        action();
        io.println("ok");
    } catch (Error e) {
        io.println("${typeof(e)}: ${e.message}");
    }
}
`

func TestStringSizeGuards_HugeCountsAndWidths_RaiseValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `show(func(): void { "ab".repeat(big); });
show(func(): void { "ab".repeat(536870913); });
show(func(): void { "ab".padStart(big); });
show(func(): void { "ab".padEnd(3000000000, "xy"); });
show(func(): void { "ab".center(big); });
io.println("ab".padStart(small) + "ab".padEnd(small) + "ab".center(small));
io.println("ab".repeat(-1).length());
io.println("ab".repeat(3) + "|" + "ab".padStart(5, "xy") + "|" + "ab".center(6, "*"));
`
	want := "ValueError: string.repeat: result exceeds 1 GiB\n" +
		"ValueError: string.repeat: result exceeds 1 GiB\n" +
		"ValueError: string.padStart: result exceeds 1 GiB\n" +
		"ValueError: string.padEnd: result exceeds 1 GiB\n" +
		"ValueError: string.center: result exceeds 1 GiB\n" +
		"ababab\n0\nababab|xyxab|**ab**\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestIntBitGuards_HugeShiftsAndPowers_RaiseValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `show(func(): void { let x = 1 << big; });
show(func(): void { let x = 1 << 67108864; });
show(func(): void { let x = 2 ** 67108864; });
show(func(): void { let x = 3 ** big; });
show(func(): void { let x = (2 ** 100) ** 1000000; });
io.println((1 << 67108863) == 2 ** 67108863);
io.println("${1 ** big} ${(-1) ** big} ${0 ** big} ${5 << 0}");
io.println("${1 << 70} ${3 ** 5}");
`
	want := "ValueError: <<: result exceeds 67108864 bits\n" +
		"ValueError: <<: result exceeds 67108864 bits\n" +
		"ValueError: **: result exceeds 67108864 bits\n" +
		"ValueError: **: result exceeds 67108864 bits\n" +
		"ValueError: **: result exceeds 67108864 bits\n" +
		"true\n1 -1 0 5\n1180591620717411303424 243\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestDecimalPowGuard_HugeExponent_RaisesValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `show(func(): void { let x = 2.5 ** 100000000; });
show(func(): void { let x = 0.5 ** -100000000; });
show(func(): void { let x = 1.5 ** small; });
io.println("${1.0 ** big} ${2.5 ** 2} ${0.5 ** -2}");
`
	want := "ValueError: **: result exceeds 67108864 bits\n" +
		"ValueError: **: result exceeds 67108864 bits\n" +
		"ValueError: **: result exceeds 67108864 bits\n" +
		"1.0 6.25 4.0\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestListSizeGuards_HugeFillAndRange_RaiseValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `show(func(): void { [1].fill(0, big); });
show(func(): void { [].fill(0, 67108865); });
show(func(): void { let r = range(0, 10000000000); });
show(func(): void { let r = zrange(big, small); });
show(func(): void { let r = (0..10000000000).toList(); });
io.println([1, 2, 3].windowed(1, big));
io.println([1, 2, 3].windowed(big));
io.println([1].fill(0, 2));
io.println("${range(3)} ${zrange(3, 0)} ${(0..3).toList()}");
`
	want := "ValueError: list.fill: result exceeds 1 GiB\n" +
		"ValueError: list.fill: result exceeds 1 GiB\n" +
		"ValueError: range: result exceeds 1 GiB\n" +
		"ValueError: zrange: result exceeds 1 GiB\n" +
		"ValueError: range.toList: result exceeds 1 GiB\n" +
		"[[1]]\n[]\n" +
		"[1, 0, 0]\n[0, 1, 2, 3] [3, 2, 1] [0, 1, 2, 3]\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestNDArraySizeGuards_HugeOrOverflowingShapes_RaiseValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `import ndarray;
show(func(): void { ndarray.zeros([big]); });
show(func(): void { ndarray.zeros([4294967296, 4294967296]); });
show(func(): void { ndarray.ones([100000, 100000]); });
show(func(): void { ndarray.full([3037000500, 3037000500], 1); });
show(func(): void { ndarray.arange(0, big); });
show(func(): void { ndarray.eye(big); });
show(func(): void { ndarray.linspace(0, 1, big); });
show(func(): void { ndarray.zeros([100000, 1]).add(ndarray.zeros([1, 100000])); });
show(func(): void { ndarray.zeros([0]).reshape([4294967296, 4294967296]); });
io.println(ndarray.arange(0, big, 4611686018427387904).toList());
io.println(ndarray.arange(10, 0, -3).toList());
io.println(ndarray.zeros([4294967296, 4294967296, 0]).size());
`
	want := "ValueError: ndarray.zeros: result exceeds 1 GiB\n" +
		"ValueError: ndarray.zeros: result exceeds 1 GiB\n" +
		"ValueError: ndarray.ones: result exceeds 1 GiB\n" +
		"ValueError: ndarray.full: result exceeds 1 GiB\n" +
		"ValueError: ndarray.arange: result exceeds 1 GiB\n" +
		"ValueError: ndarray.eye: result exceeds 1 GiB\n" +
		"ValueError: ndarray.linspace: result exceeds 1 GiB\n" +
		"ValueError: ndarray: result exceeds 1 GiB\n" +
		"ValueError: ndarray.reshape: result exceeds 1 GiB\n" +
		"[0, 4611686018427387904]\n[10, 7, 4, 1]\n0\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestFormatSpecGuard_HugeWidthOrPrecision_RaisesValueErrorOnBothBackends(t *testing.T) {
	src := sizeGuardPrelude + `string s = "x";
show(func(): void { io.println("${s:>99999999999999999999}"); });
show(func(): void { io.println("${s:.99999999999999999999}"); });
io.println("${s:>5}|${s:*^5}|");
`
	want := "ValueError: format width: result exceeds 1 GiB\n" +
		"ValueError: format precision: result exceeds 1 GiB\n" +
		"    x|**x**|\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
