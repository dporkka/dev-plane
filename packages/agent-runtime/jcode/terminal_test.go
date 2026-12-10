package jcode

import "testing"

func TestTerminalFixtures(t *testing.T) {
	cases := []struct {
		name, raw string
		terminal  bool
		failed    bool
		invalid   bool
	}{
		{"matching done", `{"type":"done","id":7}`, true, false, false},
		{"other done", `{"type":"done","id":8}`, false, false, false},
		{"ack not terminal", `{"type":"ack","id":7}`, false, false, false},
		{"context append not terminal", `{"type":"context_message_added","id":7}`, false, false, false},
		{"text done not terminal", `{"type":"text_done"}`, false, false, false},
		{"matching error", `{"type":"error","id":7,"message":"fixture error"}`, true, true, false},
		{"other error", `{"type":"error","id":8,"message":"fixture error"}`, false, false, false},
		{"missing id", `{"type":"done"}`, false, false, true},
		{"malformed id", `{"type":"done","id":"7"}`, false, false, true},
		{"malformed JSON", `{"type":"done"`, false, false, true},
		{"missing type", `{"id":7}`, false, false, true},
		{"missing error message", `{"type":"error","id":7}`, false, false, true},
		{"duplicate id", `{"type":"done","id":8,"id":7}`, false, false, true},
		{"duplicate type", `{"type":"ack","type":"done","id":7}`, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeTerminal([]byte(tc.raw), 7)
			if (err != nil) != tc.invalid || got.terminal != tc.terminal || got.failed != tc.failed {
				t.Fatalf("got %#v, %v; want terminal=%v failed=%v invalid=%v", got, err, tc.terminal, tc.failed, tc.invalid)
			}
		})
	}
}
