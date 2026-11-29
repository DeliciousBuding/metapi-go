package config

import (
	"encoding/binary"
	"math/rand"
	"net/netip"
	"strings"
	"testing"
	"testing/quick"
)

func checkAllowlist(t *testing.T, high, low uint64, bits uint8) {
	t.Helper()
	var raw [16]byte
	binary.BigEndian.PutUint64(raw[:8], high)
	binary.BigEndian.PutUint64(raw[8:], low)
	v4 := netip.AddrFrom4([4]byte(raw[12:]))
	for _, addr := range []netip.Addr{netip.AddrFrom16(raw), netip.IPv6Loopback(), v4} {
		spellings := []string{addr.String(), strings.ToUpper(addr.StringExpanded())}
		if addr.Is4() {
			mapped := netip.AddrFrom16(addr.As16())
			spellings = append(spellings, mapped.StringExpanded(), strings.ToUpper(mapped.String()))
		}
		if addr == netip.IPv6Loopback() {
			spellings = append(spellings, "127.0.0.1")
		}
		for _, entry := range spellings {
			p, err := CompileIPAllowlist([]string{entry})
			if err != nil {
				t.Fatal(err)
			}
			for _, client := range spellings {
				if !p.Allows(client) || NormalizeIP(entry) != NormalizeIP(client) {
					t.Fatalf("equivalent entry %q and client %q disagree", entry, client)
				}
			}
			if p.Allows(addr.Next().String()) || addr.Is6() && p.Allows(addr.WithZone("test0").String()) {
				t.Fatalf("unexpected exact match for %s", addr)
			}
		}
		p, err := CompileIPAllowlist(spellings)
		if err != nil || len(p.prefixes) != 1 {
			t.Fatalf("equivalent exact addresses produced %d prefixes: %v", len(p.prefixes), err)
		}
	}
	prefix := netip.PrefixFrom(v4, int(bits%33))
	other := netip.AddrFrom4([4]byte(raw[:4]))
	p, err := CompileIPAllowlist([]string{prefix.String(), prefix.Masked().String()})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.prefixes) != 1 {
		t.Fatalf("CIDR host bits produced duplicate prefixes for %s", prefix)
	}
	for _, client := range []netip.Addr{other, v4, prefix.Masked().Addr()} {
		if p.Allows(netip.AddrFrom16(client.As16()).StringExpanded()) != prefix.Contains(client) {
			t.Fatalf("%s membership differs for %s", prefix, client)
		}
	}
	invalid, err := CompileIPAllowlist([]string{v4.String(), "fe80::1%test0"})
	if err == nil || invalid.Allows(v4.String()) || (IPAllowlist{}).Allows(v4.String()) {
		t.Fatal("invalid or zero policy granted access")
	}
}

func TestPropertyIPAllowlist(t *testing.T) {
	unrestricted, err := CompileIPAllowlist(nil)
	if err != nil || !unrestricted.Allows("192.0.2.1") || (IPAllowlist{}).Allows("192.0.2.1") {
		t.Fatal("empty configuration or uninitialized policy has the wrong default")
	}
	err = quick.Check(func(high, low uint64, bits uint8) bool {
		checkAllowlist(t, high, low, bits)
		return true
	}, &quick.Config{Rand: rand.New(rand.NewSource(1))})
	if err != nil {
		t.Fatal(err)
	}
}

func FuzzIPAllowlist(f *testing.F) {
	f.Add(uint64(0), uint64(0xffffc0000201), uint8(24))
	f.Add(uint64(0), uint64(1), uint8(0))
	f.Fuzz(checkAllowlist)
}
