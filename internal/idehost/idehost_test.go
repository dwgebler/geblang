package idehost

import (
	"strings"
	"testing"
)

func TestCheckRejectsWildcardHosts(t *testing.T) {
	for _, host := range []string{"", " ", "0.0.0.0", "::", "[::]", "0:0:0:0:0:0:0:0", "::0", "::ffff:0.0.0.0", "::%eth0"} {
		err := Check(host)
		if err == nil || !strings.Contains(err.Error(), "concrete interface address") {
			t.Errorf("Check(%q) = %v, want wildcard rejection", host, err)
		}
	}
	for _, host := range []string{"127.0.0.1", "::1", "localhost", "192.168.1.10", "fe80::1%eth0"} {
		if err := Check(host); err != nil {
			t.Errorf("Check(%q) = %v, want accepted", host, err)
		}
	}
}

func TestListenRejectsWildcardBeforeBinding(t *testing.T) {
	if ln, err := Listen("0.0.0.0", 0); err == nil {
		_ = ln.Close()
		t.Fatal("Listen bound a wildcard host")
	}
	ln, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
}
