//go:build !cgo

package client

// Never send a bundled credential without Security.framework verification.
func signedPeer(int) bool { return false }
