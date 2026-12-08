package buildrecipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

const maxRecipeBytes = 64 << 10

// exactObject rejects unknown, duplicate, missing and null keys.
func exactObject(raw []byte, keys ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("expected object")
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return nil, err
		}
		k, ok := tok.(string)
		if !ok || !allowed[k] || out[k] != nil {
			return nil, fmt.Errorf("unexpected or duplicate key")
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, fmt.Errorf("null field")
		}
		out[k] = v
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data")
	}
	if len(out) != len(keys) {
		return nil, fmt.Errorf("missing fields")
	}
	return out, nil
}
func Decode(in io.Reader) (Recipe, error) {
	var r Recipe
	raw, err := io.ReadAll(io.LimitReader(in, maxRecipeBytes+1))
	if err != nil {
		return r, err
	}
	if len(raw) > maxRecipeBytes {
		return r, fmt.Errorf("recipe too large")
	}
	fields, err := exactObject(raw, "version", "name", "source_sha256", "toolchain_sha256", "dependencies_sha256", "policy_sha256", "target", "style", "packages")
	if err != nil {
		return r, err
	}
	var packages []json.RawMessage
	if err := json.Unmarshal(fields["packages"], &packages); err != nil {
		return r, err
	}
	for _, p := range packages {
		obj, err := exactObject(p, "name", "requires")
		if err != nil {
			return r, err
		}
		var deps []json.RawMessage
		if err := json.Unmarshal(obj["requires"], &deps); err != nil {
			return r, err
		}
		for _, v := range deps {
			if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				return r, fmt.Errorf("null dependency")
			}
		}
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	_, err = r.Order()
	return r, err
}
