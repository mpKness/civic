//go:build !(linux || darwin)

package web

func diskSpace(string) (total, free uint64, ok bool) { return 0, 0, false }
