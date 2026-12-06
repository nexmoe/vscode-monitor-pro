package main

import "github.com/shirou/gopsutil/v4/net"

// netInterfaceSample is the part of a platform interface row that the network
// metric publishes. It stays platform-neutral so the mapping below can be
// exercised on every build platform, including those without the Win32 API.
type netInterfaceSample struct {
	Name      string
	InOctets  uint64
	OutOctets uint64
}

// ioCountersFromInterface keeps the gopsutil field names that the handlers and
// the TypeScript adapter already read, so choosing an interface by a different
// rule does not change the HTTP payload.
func ioCountersFromInterface(sample netInterfaceSample) net.IOCountersStat {
	return net.IOCountersStat{
		Name:      sample.Name,
		BytesSent: sample.OutOctets,
		BytesRecv: sample.InOctets,
	}
}
