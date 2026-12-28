package target_test

import (
	"net/netip"
	"testing"

	"github.com/sntns/nemo/next/pkg/target"
)

func TestIPAMEqual(t *testing.T) {
	newIPAM := func(changePool func(pool *target.IPAMPool)) target.IPAM {
		pool := target.IPAMPool{
			Subnet:             netip.MustParsePrefix("10.86.0.0/16"),
			IPRange:            netip.MustParsePrefix("10.86.4.0/24"),
			Gateway:            netip.MustParseAddr("10.86.4.1"),
			AuxiliaryAddresses: map[string]netip.Addr{"router": netip.MustParseAddr("10.86.4.2")},
		}
		changePool(&pool)
		return target.IPAM{Driver: "default", Options: map[string]string{"a": "b"}, Pools: []target.IPAMPool{pool}}
	}
	ipam := newIPAM(func(*target.IPAMPool) {})
	otherDriver := ipam
	otherDriver.Driver = "infoblox"
	otherOptions := ipam
	otherOptions.Options = nil

	if !ipam.Equal(newIPAM(func(*target.IPAMPool) {})) {
		t.Error("expected the same addresses to be equal")
	}
	differentIPAMs := map[string]target.IPAM{
		"driver":  otherDriver,
		"options": otherOptions,
		"subnet":  newIPAM(func(pool *target.IPAMPool) { pool.Subnet = netip.MustParsePrefix("10.87.0.0/16") }),
		"range":   newIPAM(func(pool *target.IPAMPool) { pool.IPRange = netip.Prefix{} }),
		"gateway": newIPAM(func(pool *target.IPAMPool) { pool.Gateway = netip.Addr{} }),
		"aux":     newIPAM(func(pool *target.IPAMPool) { pool.AuxiliaryAddresses = nil }),
	}
	for name, otherIPAM := range differentIPAMs {
		if ipam.Equal(otherIPAM) {
			t.Errorf("expected another %s to be a difference", name)
		}
	}
}
