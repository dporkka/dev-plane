package factoryspec

import (
	"encoding/json"
	"fmt"
)

func CheckJSON(d *json.Decoder, depth int) error {
	if depth > 32 {
		return fmt.Errorf("matrix nesting exceeds limit")
	}
	t, e := d.Token()
	if e != nil {
		return e
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return e
			}
			k, ok := key.(string)
			if !ok || seen[k] {
				return fmt.Errorf("duplicate or invalid matrix key")
			}
			seen[k] = true
			if e = CheckJSON(d, depth+1); e != nil {
				return e
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim('}') {
			return fmt.Errorf("invalid matrix object")
		}
	case json.Delim('['):
		for d.More() {
			if e = CheckJSON(d, depth+1); e != nil {
				return e
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim(']') {
			return fmt.Errorf("invalid matrix array")
		}
	case json.Delim('}'), json.Delim(']'):
		return fmt.Errorf("unexpected delimiter")
	}
	return nil
}
