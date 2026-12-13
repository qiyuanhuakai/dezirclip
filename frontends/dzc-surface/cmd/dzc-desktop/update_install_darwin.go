package main

import (
	"context"
	"errors"
	"os"
)

func mygoUpdateTarget() (string, string) { return "", "replace_portable_manually" }
func takeMyGoUpdateWindowPipe() *os.File { return nil }
func preflightMyGoUpdate(context.Context, *mygoInstallRequest) error {
	return errors.New("use the signed macOS application bundle")
}
func prepareMyGoUpdate(mygoInstallRequest) (*mygoUpdateHandoff, error) {
	return nil, errors.New("macOS in-place update unsupported")
}
func registerMiddleShortcut(func()) error { return errors.New("mouse shortcuts unavailable") }
func unregisterMiddleShortcut()           {}
