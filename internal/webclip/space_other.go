//go:build !unix && !windows

package webclip

func checkArchiveTempSpace(string) error { return nil }
