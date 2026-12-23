package bytecode_test

import (
	"testing"

	"geblang/internal/version"
)

func TestSemver_ComparesAndMatchesRanges(t *testing.T) {
	for name, tc := range map[string]struct{ expr, want string }{
		"numeric parts":        {`semver.compare("1.9.0", "1.10.0")`, "-1"},
		"equal":                {`semver.compare("1.54", "v1.54.0")`, "0"},
		"major only":           {`semver.compare("2", "1.99.99")`, "1"},
		"pre-release":          {`semver.compare("1.54.0-rc.1", "1.54.0")`, "-1"},
		"short pre-release":    {`semver.compare("1.54-rc.2", "1.54.0-rc.10")`, "-1"},
		"build ignored":        {`semver.compare("1.0.0+a", "1.0.0+b")`, "0"},
		"named arguments":      {`semver.compare(b: "1", a: "2")`, "1"},
		"range":                {`semver.satisfies("1.54.0", ">=1.50 <2.0")`, "true"},
		"range upper bound":    {`semver.satisfies("2.0.0", ">=1.50 <2.0")`, "false"},
		"bare version":         {`semver.satisfies("1.2.0", "1.2")`, "true"},
		"spaced operator":      {`semver.satisfies("1.3", "> 1.2 != 1.4")`, "true"},
		"excluded":             {`semver.satisfies("1.4", ">1.2 !=1.4")`, "false"},
		"pre-release below":    {`semver.satisfies("1.54.0-rc.1", ">=1.54")`, "false"},
		"valid":                {`semver.isValid("v1.2.3-beta+build")`, "true"},
		"invalid":              {`[semver.isValid("1.x"), semver.isValid(""), semver.isValid("1.2.3.4"), semver.isValid("01.2"), semver.isValid(" 1.2")]`, "[false, false, false, false, false]"},
		"invalid version":      {`semver.compare("1.0", "latest")`, `ValueError: semver.compare: invalid version "latest"`},
		"invalid operator":     {`semver.satisfies("1.0", "~1.0")`, `ValueError: semver.satisfies: invalid range "~1.0"`},
		"unknown operator":     {`semver.satisfies("1.0", "=>1.0")`, `ValueError: semver.satisfies: invalid range "=>1.0"`},
		"later part invalid":   {`semver.satisfies("1.0", ">2 junk")`, `ValueError: semver.satisfies: invalid range ">2 junk"`},
		"trailing operator":    {`semver.satisfies("1.0", ">=")`, `ValueError: semver.satisfies: invalid range ">="`},
		"empty range":          {`semver.satisfies("1.0", " ")`, `ValueError: semver.satisfies: invalid range " "`},
		"wrong type":           {`semver.compare(1 as any, "1")`, "TypeError: semver.compare a must be string, got int"},
		"function value":       {`["1.10", "1.9"].map((string v) => semver.compare(v, "1.9.5"))`, "[1, -1]"},
		"running version":      {`sys.version()`, version.Geblang},
		"running version used": {`semver.satisfies(sys.version(), ">=1.54")`, "true"},
	} {
		t.Run(name, func(t *testing.T) {
			evaluated, compiled := parityOutputsStdlib(t, "import io;\nimport semver;\nimport sys;\ntry { io.println("+tc.expr+"); } catch (Error e) { io.println(\"${typeof(e)}: ${e.message}\"); }\n")

			if evaluated != tc.want+"\n" || compiled != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}
