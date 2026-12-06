package main

import "testing"

func TestIOCountersFromInterface(t *testing.T) {
	const (
		name      = "Ethernet 2"
		inOctets  = 1<<40 + 12345
		outOctets = 1<<40 + 67890
	)

	got := ioCountersFromInterface(netInterfaceSample{
		Name:      name,
		InOctets:  inOctets,
		OutOctets: outOctets,
	})

	if got.Name != name {
		t.Errorf("Name = %q, want %q", got.Name, name)
	}
	if got.BytesRecv != inOctets {
		t.Errorf("BytesRecv = %d, want %d", got.BytesRecv, inOctets)
	}
	if got.BytesSent != outOctets {
		t.Errorf("BytesSent = %d, want %d", got.BytesSent, outOctets)
	}
}
