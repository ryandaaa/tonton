//go:build !unix

package main

import "os"

func openMediaSourceFile(path string) (*os.File, error) { return os.Open(path) }
