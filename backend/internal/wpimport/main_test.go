package wpimport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
)

// TestMain keeps the tests off the network. Fixture sites answer on loopback
// addresses, but some fixtures name a home such as http://x that the import
// then reads; a real DNS query for it can take seconds on a machine with a
// search domain, and the client asks again after a failure. Names in
// /etc/hosts (localhost) still resolve; a test that needs another name
// passes its own Lookup, such as loopbackLookup.
func TestMain(m *testing.M) {
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("no DNS in wpimport tests")
		},
	}
	os.Exit(m.Run())
}

// loopbackLookup resolves every name to 127.0.0.1, for fixtures that need a
// host name of their own (www.localhost).
func loopbackLookup(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}
