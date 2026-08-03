//go:build !windows

package main

// Stub voor niet-Windows builds: geen systeem-loopback beschikbaar.
func startLoopbackEnergy(cb func(float64)) {}
func SetAudioProc(on bool) {}
