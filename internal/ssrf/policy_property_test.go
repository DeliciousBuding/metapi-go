package ssrf

import (
	"encoding/binary"
	"errors"
	"math/rand"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/quick"
)

func checkAddrPolicy(t *testing.T, high, low uint64) {
	t.Helper()
	var raw [16]byte
	binary.BigEndian.PutUint64(raw[:], high)
	binary.BigEndian.PutUint64(raw[8:], low)
	v4 := netip.AddrFrom4([4]byte(raw[12:]))
	mapped := netip.AddrFrom16(v4.As16())
	for _, base := range []netip.Addr{v4, mapped, netip.AddrFrom16(raw)} {
		for _, addr := range []netip.Addr{base, base.WithZone("test0")} {
			site, public := IsForbiddenSiteAddr(addr), IsUnsafePublicAddr(addr)
			if site && !public || site != IsForbiddenSiteAddr(base.Unmap()) || public != IsUnsafePublicAddr(base.Unmap()) {
				t.Fatalf("inconsistent address class for %v", addr)
			}
			host := " [" + strings.ToUpper(addr.StringExpanded()) + "] "
			if IsForbiddenSiteHostname(host) != site || IsForbiddenPublicHost(host) != (addr.Zone() != "" || public) {
				t.Fatalf("host and literal disagree: %q", host)
			}
		}
	}
}

func TestPropertyAddressPolicy(t *testing.T) {
	for _, text := range []string{"64:ff9b::1", "64:ff9b:1::1", "fd00:ec2::254", "::", "::1", "fe80::1"} {
		raw := netip.MustParseAddr(text).As16()
		checkAddrPolicy(t, binary.BigEndian.Uint64(raw[:8]), binary.BigEndian.Uint64(raw[8:]))
	}
	for _, h := range []string{"", "METAdata.", "Instance-Data", "[METADATA.GOOGLE.INTERNAL.]"} {
		if !IsForbiddenSiteHostname(h) || !IsForbiddenPublicHost(h) {
			t.Fatalf("host class differs for %q", h)
		}
	}
	err := quick.Check(func(a, b uint64) bool { checkAddrPolicy(t, a, b); return true }, &quick.Config{Rand: rand.New(rand.NewSource(3))})
	if err != nil {
		t.Fatal(err)
	}
}

func FuzzAddressPolicy(f *testing.F) {
	f.Add(uint64(0x0064ff9b00000000), uint64(1))
	f.Add(uint64(0), uint64(0xffffc0000201))
	f.Fuzz(checkAddrPolicy)
}

func TestPropertyPinnedDial(t *testing.T) {
	const host = "upstream.example"
	pool := []string{"192.0.2.5", "::ffff:192.0.2.7", "2001:db8::8", "127.0.0.1", "fe80::a"}
	rng := rand.New(rand.NewSource(4))
	for _, public := range []bool{false, true} {
		for range 64 {
			network := []string{"tcp", "tcp4", "tcp6"}[rng.Intn(3)]
			answers := make([]netip.Addr, rng.Intn(7))
			var want []string
			blocked := false
			for i := range answers {
				idx := rng.Intn(len(pool))
				a := netip.MustParseAddr(pool[idx])
				answers[i] = a
				blocked = blocked || idx == 4 || public && idx == 3
				u := a.Unmap()
				if network == "tcp" || network == "tcp4" && u.Is4() || network == "tcp6" && u.Is6() {
					want = append(want, netip.AddrPortFrom(u, 443).String())
				}
			}
			if blocked {
				want = nil
			}
			resolver := &fakeNetIPResolver{answers: map[string][]netip.Addr{host: answers}}
			dialer := &recordingDialer{err: errors.New("fixture: dial failed")}
			factory := NewSiteDialContext
			if public {
				factory = NewPublicOnlyDialContext
			}
			_, err := factory(resolver, dialer.DialContext)(t.Context(), network, host+":443")
			if err == nil || !slices.Equal(resolver.lookups, []string{host}) || !slices.Equal(dialer.addresses, want) {
				t.Fatalf("%s answers=%v dialed=%v want=%v err=%v", network, answers, dialer.addresses, want, err)
			}
		}
	}
}
