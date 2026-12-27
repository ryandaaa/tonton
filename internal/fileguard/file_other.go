//go:build !unix

package fileguard

import "os"

func openLibraryRegular(root *os.Root, name string) (*os.File, error) { return root.Open(name) }
