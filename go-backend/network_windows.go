//go:build windows

package main

import (
	"unsafe"

	"github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/windows"
)

var procGetBestRoute2 = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetBestRoute2")

// defaultRouteInterfaceCounters returns the interface that carries the system's
// default route. The metric describes what the system is using, not which
// adapter happens to be busiest: a rate-maximising choice would move to another
// interface whenever a large transfer runs there, and an enumeration-order
// choice would report zero whenever the first adapter is idle or virtual.
//
// A machine without a default route (offline, or connected only to a local
// subnet) yields no counters instead of an arbitrary adapter. Reporting zero is
// the honest reading there; a guess would turn absent connectivity into
// plausible-looking traffic figures.
func defaultRouteInterfaceCounters() ([]net.IOCountersStat, bool) {
	var (
		destination windows.RawSockaddrInet
		source      windows.RawSockaddrInet
		route       windows.MibIpForwardRow2
	)
	// The unspecified address makes the lookup resolve the default route.
	destination.Family = windows.AF_INET

	// Naming no interface leaves the selection to the system's own best-route
	// decision, so route and interface metrics are applied as Windows applies
	// them instead of being recomputed here.
	status, _, _ := procGetBestRoute2.Call(
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&destination)),
		0,
		uintptr(unsafe.Pointer(&route)),
		uintptr(unsafe.Pointer(&source)),
	)
	if status != 0 {
		return []net.IOCountersStat{}, true
	}

	row := windows.MibIfRow2{
		InterfaceLuid:  route.InterfaceLuid,
		InterfaceIndex: route.InterfaceIndex,
	}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
		return []net.IOCountersStat{}, true
	}

	return []net.IOCountersStat{ioCountersFromInterface(netInterfaceSample{
		Name:      windows.UTF16ToString(row.Alias[:]),
		InOctets:  row.InOctets,
		OutOctets: row.OutOctets,
	})}, true
}
