//go:build !windows

package main

func openBulk(*transferQueue) (bulkRuntime, error) { return nil, nil }
