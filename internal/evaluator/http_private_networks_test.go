package evaluator

import (
	"net/netip"
	"testing"
)

func TestIsPublicAddress_RefusesEveryNonPublicRange(t *testing.T) {
	nonPublic := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "255.255.255.255", "224.0.0.1", "198.18.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::1",
		"::7f00:1", "::ffff:0:7f00:1", "fec0::1",
	}
	public := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"}

	for _, text := range nonPublic {
		if isPublicAddress(netip.MustParseAddr(text)) {
			t.Errorf("%s classed as public", text)
		}
	}
	for _, text := range public {
		if !isPublicAddress(netip.MustParseAddr(text)) {
			t.Errorf("%s classed as non-public", text)
		}
	}
}
