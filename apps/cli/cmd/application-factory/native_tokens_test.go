package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeTokenExports(t *testing.T) {
	for format, want := range map[string]string{
		"json":       "77c141bdc555bbf74bd873173571f0a0363936b73efc81bd4f17b3ec3ea4df12",
		"typescript": "57d0966753bf1eb27dc8365d8f459fe7fa7d2ac98a56c69fecf37e686a1b863a",
		"license":    "42f56369ac06362dbfe433d2d50b178bf74c369a55ea22337ab40fd9433521bf",
	} {
		t.Run(format, func(t *testing.T) {
			var out bytes.Buffer
			if err := run([]string{"native-tokens", format}, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			if digest(out.Bytes()) != want {
				t.Fatal("unverified export", format)
			}
		})
	}
	var out bytes.Buffer
	if err := run([]string{"native-tokens", "json"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var token struct {
		Version int                        `json:"schemaVersion"`
		Unit    string                     `json:"unit"`
		Themes  map[string]json.RawMessage `json:"themes"`
	}
	if err := json.Unmarshal(out.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	if token.Version != 1 || token.Unit != "logical-points" || len(token.Themes) != 7 {
		t.Fatal("unexpected public token schema")
	}
	for _, format := range []string{"", "../../LICENSE", "premium", "mobile-shell"} {
		out.Reset()
		if err := run([]string{"native-tokens", format}, strings.NewReader(""), &out); err == nil || out.Len() != 0 {
			t.Fatal("unexpected export", format)
		}
	}
}
