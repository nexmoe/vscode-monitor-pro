//go:build !windows

package main

// The Go backend is only shipped on Windows; other platforms keep using
// nvidia-smi or mactop, so the aggregate handler must still compile and report
// no Go-side GPU data here.
func queryGPUUtilization() []gpuAdapter {
	return nil
}
