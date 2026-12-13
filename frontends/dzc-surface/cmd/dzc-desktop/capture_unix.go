//go:build darwin || linux

package main

func grantResidentFocus() error { return nil }

func grantMainFocus(int) error { return nil }
