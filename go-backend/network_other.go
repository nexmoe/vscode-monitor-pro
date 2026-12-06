//go:build !windows

package main

import "github.com/shirou/gopsutil/v4/net"

// defaultRouteInterfaceCounters has no platform implementation here. The Go
// backend only ships on Windows, so the non-Windows builds exist for tests and
// local runs and keep gopsutil's interface enumeration.
func defaultRouteInterfaceCounters() ([]net.IOCountersStat, bool) {
	return nil, false
}
