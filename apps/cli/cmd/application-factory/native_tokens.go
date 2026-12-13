package main

import (
	"fmt"
	"io"
)

// Native token exports are public, immutable assets from the same reviewed
// Syntyr revision as the web scaffold. Export does not enable a native runtime.
func writeNativeTokens(format string, out io.Writer) error {
	var pin templatePin
	switch format {
	case "json":
		pin = templatePin{Source: "templates/syntyr-native.json.txt", SHA256: "77c141bdc555bbf74bd873173571f0a0363936b73efc81bd4f17b3ec3ea4df12"}
	case "typescript":
		pin = templatePin{Source: "templates/syntyr-native.ts.txt", SHA256: "57d0966753bf1eb27dc8365d8f459fe7fa7d2ac98a56c69fecf37e686a1b863a"}
	case "license":
		pin = templatePin{Source: "templates/syntyr-license.txt", SHA256: "42f56369ac06362dbfe433d2d50b178bf74c369a55ea22337ab40fd9433521bf"}
	default:
		return fmt.Errorf("unsupported native token format")
	}
	data, err := templates.ReadFile(pin.Source)
	if err != nil {
		return err
	}
	if err = verifyPin(pin, data); err != nil {
		return err
	}
	n, err := out.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
