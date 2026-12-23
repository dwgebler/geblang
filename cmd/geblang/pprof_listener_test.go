package main

import (
	"strings"
	"testing"
)

func TestPprofListener_RefusesWildcardAddresses(t *testing.T) {
	for _, addr := range []string{":6060", "0.0.0.0:6060", "[::]:6060"} {
		ln, err := pprofListener(addr)

		if err == nil {
			_ = ln.Close()
			t.Errorf("pprofListener(%q) bound a wildcard address", addr)
		} else if !strings.Contains(err.Error(), "every interface") {
			t.Errorf("pprofListener(%q) = %v, want the wildcard refusal", addr, err)
		}
	}
}

func TestPprofListener_BindsAConcreteInterface(t *testing.T) {
	ln, err := pprofListener("127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
}
