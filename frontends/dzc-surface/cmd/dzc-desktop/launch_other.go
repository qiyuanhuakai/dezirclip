//go:build !darwin

package main

func run() error { return runSupervised() }
