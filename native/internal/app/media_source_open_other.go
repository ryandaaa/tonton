//go:build !unix

package app

import "os"

func openMediaSourceFile(path string) (*os.File, error) { return os.Open(path) }
