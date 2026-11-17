//go:build !unix

package project

// ldev supports macOS and Linux only; this reference makes other platforms fail to build with a
// readable error instead of a list of missing functions.
var _ = ldevSupportsOnlyMacOSAndLinux
