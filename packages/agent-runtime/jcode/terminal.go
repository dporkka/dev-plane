// Package jcode contains an offline wire-decoding foundation. No live
// provider, transport, tool execution or daemon attachment is registered.
package jcode

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

type terminalResult struct {
	terminal bool
	failed   bool
}

// decodeTerminal classifies terminal frames from Jcode v0.90.0
// (a7f005e8c86767d95f2a78ea68635d973595db0d, jcode-protocol/src/wire.rs).
// Request acknowledgement and context-only additions never complete a turn.
// This helper cannot establish session ownership or daemon quiescence.
func decodeTerminal(raw []byte, requestID uint64) (terminalResult, error) {
	var zero terminalResult
	if len(raw) > 64*1024 {
		return zero, errors.New("oversize fixture frame")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return zero, errors.New("invalid fixture object")
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return zero, errors.New("invalid fixture key")
		}
		k, ok := key.(string)
		if !ok {
			return zero, errors.New("invalid fixture key")
		}
		if _, ok := fields[k]; ok {
			return zero, errors.New("duplicate fixture key")
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return zero, errors.New("invalid fixture value")
		}
		fields[k] = v
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return zero, errors.New("invalid fixture end")
	}
	if _, err := d.Token(); err != io.EOF {
		return zero, errors.New("trailing fixture data")
	}
	var typ string
	if json.Unmarshal(fields["type"], &typ) != nil || typ == "" {
		return zero, errors.New("invalid fixture type")
	}
	if typ != "done" && typ != "error" {
		return zero, nil
	}
	var id *uint64
	if json.Unmarshal(fields["id"], &id) != nil || id == nil {
		return zero, errors.New("invalid terminal id")
	}
	if typ == "error" {
		var message *string
		if json.Unmarshal(fields["message"], &message) != nil || message == nil {
			return zero, errors.New("invalid error frame")
		}
	}
	if *id != requestID {
		return zero, nil
	}
	return terminalResult{terminal: true, failed: typ == "error"}, nil
}
