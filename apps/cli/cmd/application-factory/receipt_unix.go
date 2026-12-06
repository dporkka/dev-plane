//go:build unix

package main

import (
	"os"
	"syscall"
)

func openReceiptPath(path string) (*os.File, error) {
	// Even a racing replacement with a FIFO cannot stall open on Unix.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}

func openRootedFoundationPath(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}
