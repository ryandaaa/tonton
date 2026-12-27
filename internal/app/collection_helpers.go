package app

import (
	"slices"
)

func add(v []string, k string) []string {
	if !slices.Contains(v, k) {
		return append(v, k)
	}
	return v
}
func remove(v []string, k string) []string {
	return slices.DeleteFunc(v, func(x string) bool { return k == x })
}
func toggle(v []string, k string) []string {
	if slices.Contains(v, k) {
		return remove(v, k)
	}
	return append(v, k)
}
