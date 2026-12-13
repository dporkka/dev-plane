//go:build linux

package securityscan

import "testing"

func TestDeriveFlatNPMInventory(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		ok        bool
		count     int
	}{
		{"flat", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"version":"1.0.0"},"node_modules/@scope/pkg":{"version":"2.0.0"}}}`, true, 2},
		{"v2", `{"lockfileVersion":2,"packages":{"":{},"node_modules/example":{"version":"1.0.0"}}}`, false, 0},
		{"link", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"version":"1.0.0","link":true}}}`, false, 0},
		{"alias", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"name":"other","version":"1.0.0"}}}`, false, 0},
		{"nested", `{"lockfileVersion":3,"packages":{"":{},"node_modules/a/node_modules/b":{"version":"1.0.0"}}}`, false, 0},
		{"missing root", `{"lockfileVersion":3,"packages":{"node_modules/example":{"version":"1.0.0"}}}`, false, 0},
		{"wrong spec", `{"lockfileVersion":3,"packages":{"":{"dependencies":{"example":"2.0.0"}},"node_modules/example":{"version":"1.0.0"}}}`, false, 0},
		{"missing dependency", `{"lockfileVersion":3,"packages":{"":{"dependencies":{"missing":"1.0.0"}},"node_modules/example":{"version":"1.0.0"}}}`, false, 0},
		{"encoded separator", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"version":"1.0.0","resolved":"https://registry.npmjs.org/example%2F-/example-1.0.0.tgz"}}}`, false, 0},
		{"scoped registry", `{"lockfileVersion":3,"packages":{"":{},"node_modules/@scope/pkg":{"version":"2.0.0","resolved":"https://registry.npmjs.org/@scope/pkg/-/pkg-2.0.0.tgz"}}}`, true, 1},
		{"wrong tarball", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"version":"1.0.0","resolved":"https://registry.npmjs.org/other/-/other-1.0.0.tgz"}}}`, false, 0},
		{"nonregistry", `{"lockfileVersion":3,"packages":{"":{},"node_modules/example":{"version":"1.0.0","resolved":"file:../example"}}}`, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := deriveFlatNPMInventory([]byte(tc.raw))
			if (e == nil) != tc.ok {
				t.Fatalf("unexpected inventory verdict: %v", e)
			}
			if tc.ok && len(got) != tc.count {
				t.Fatal("wrong inventory count")
			}
		})
	}
}
