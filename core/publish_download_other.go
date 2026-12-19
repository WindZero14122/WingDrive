//go:build !android || !arm64

package main

func publishDownload(src, dest string) error { return publish(src, dest) }
