//go:build !windows

package main

// The Go backend is only shipped on Windows; other platforms keep using
// nvidia-smi or mactop. ok is false so the sampler never publishes a reading
// this build cannot produce.
func queryGPUUtilizationPlatform() ([]gpuAdapter, bool) {
	return nil, false
}
