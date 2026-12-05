//go:build !unix

package main

import "os"

// Non-Unix callers must use a trusted local parent directory. The common
// path and descriptor checks still reject nonregular and substituted files.
func openReceiptPath(path string) (*os.File, error) { return os.Open(path) }

// Non-Unix callers must select a trusted checkout; common type and identity
// checks still apply.
func openRootedFoundationPath(root *os.Root, name string) (*os.File, error) { return root.Open(name) }
