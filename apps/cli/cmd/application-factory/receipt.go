package main

import (
	"fmt"
	"os"
)

// The receipt is an operator-selected regular file, never a device or stream.
// Check the opened descriptor as well as the path to reject substitution.
func openReceipt(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maxHandoffBytes {
		return nil, fmt.Errorf("receipt must be a bounded regular file")
	}
	file, err := openReceiptPath(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !after.Mode().IsRegular() || after.Size() > maxHandoffBytes || !os.SameFile(before, after) {
		_ = file.Close()
		return nil, fmt.Errorf("receipt changed or is not a bounded regular file")
	}
	return file, nil
}
