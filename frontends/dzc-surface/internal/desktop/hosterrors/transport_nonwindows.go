//go:build !windows

package hosterrors

func nativeTransportFailure(error) bool { return false }
