package outputview

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPreserveRawBeforeFilter(t *testing.T) {
	root := privateDir(t)
	raw := Result{Stdout: bytes.Repeat([]byte("pass detail\n"), 1000), ExitCode: 0}
	p := Policy{Enabled: true, MinBytes: 100, Profile: "pytest"}
	calls := 0
	got, e := Present(context.Background(), root, raw, p, func(_ context.Context, profile string, input []byte) ([]byte, error) {
		calls++
		if profile != "pytest" || !bytes.Equal(input, raw.Stdout) {
			t.Fatal("wrong input")
		}
		entries, e := os.ReadDir(root)
		if e != nil || len(entries) != 1 {
			t.Fatalf("raw not committed first: %v %v", entries, e)
		}
		captured, e := ReadCapture(root, strings.TrimSuffix(entries[0].Name(), ".json"))
		if e != nil || !bytes.Equal(captured.Stdout, raw.Stdout) {
			t.Fatalf("capture: %v", e)
		}
		input[0] = 'X'
		return []byte("passed"), nil
	})
	if e != nil || !got.Compacted || got.ExitCode != 0 || string(got.Stdout) != "passed" || calls != 1 || raw.Stdout[0] != 'p' {
		t.Fatalf("%+v %v", got, e)
	}
	r, e := ReadCapture(root, got.RawSHA256)
	if e != nil || !bytes.Equal(r.Stdout, raw.Stdout) {
		t.Fatal("raw evidence changed", e)
	}
}

func TestFailClosedRouting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result Result
		policy Policy
	}{
		{"failure", Result{Stdout: []byte("failure details"), ExitCode: 1}, Policy{true, 1, "pytest"}},
		{"stderr", Result{Stdout: []byte("pass"), Stderr: []byte("warning")}, Policy{true, 1, "pytest"}},
		{"small", Result{Stdout: []byte("ok")}, Policy{true, 100, "pytest"}},
		{"disabled", Result{Stdout: []byte("ok")}, Policy{false, 1, "pytest"}},
		{"unsupported", Result{Stdout: []byte("ok")}, Policy{true, 1, "git-log"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := Present(context.Background(), privateDir(t), tc.result, tc.policy, func(context.Context, string, []byte) ([]byte, error) { t.Fatal("unexpected filter"); return nil, nil })
			if e != nil || r.Compacted || r.ExitCode != tc.result.ExitCode || !bytes.Equal(r.Stdout, tc.result.Stdout) || !bytes.Equal(r.Stderr, tc.result.Stderr) {
				t.Fatalf("%+v %v", r, e)
			}
		})
	}
}
func TestFilterFailureAndExpansionFallBack(t *testing.T) {
	raw := Result{Stdout: []byte("long output")}
	for _, f := range []Filter{func(context.Context, string, []byte) ([]byte, error) { return nil, errors.New("failed") }, func(context.Context, string, []byte) ([]byte, error) { return []byte("much longer output"), nil }, func(context.Context, string, []byte) ([]byte, error) { return nil, nil }} {
		r, e := Present(context.Background(), privateDir(t), raw, Policy{true, 1, "pytest"}, f)
		if e != nil || r.Compacted || !bytes.Equal(r.Stdout, raw.Stdout) {
			t.Fatalf("%+v %v", r, e)
		}
	}
}
func TestCaptureReplayAndTamper(t *testing.T) {
	root := privateDir(t)
	raw := Result{Stdout: []byte("raw"), Stderr: []byte("err"), ExitCode: 7}
	a, e := Present(context.Background(), root, raw, Policy{}, nil)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Present(context.Background(), root, raw, Policy{}, nil)
	if e != nil || a.RawSHA256 != b.RawSHA256 {
		t.Fatalf("%+v %v", b, e)
	}
	path := filepath.Join(root, a.RawSHA256+".json")
	if e = os.Chmod(path, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadCapture(root, a.RawSHA256); e == nil {
		t.Fatal("tamper accepted")
	}
	if _, e = Present(context.Background(), root, raw, Policy{}, nil); e == nil {
		t.Fatal("tamper overwritten")
	}
}
func TestArgumentIntegrity(t *testing.T) {
	root := privateDir(t)
	path := filepath.Join(root, "fake-rtk")
	// The executable receives ONLY the fixed pipe argv; shell syntax in stdin is data.
	script := "#!/bin/sh\n[ \"$#\" = 3 ] && [ \"$1\" = pipe ] && [ \"$2\" = -f ] && [ \"$3\" = pytest ] || exit 9\ncat\n"
	if e := os.WriteFile(path, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	input := []byte("$(touch SHOULD_NOT_EXIST); echo 'quoted'\n")
	r, e := RTKFilter(path)(context.Background(), "pytest", input)
	if e != nil || !bytes.Equal(r, input) {
		t.Fatalf("%q %v", r, e)
	}
	if _, e = RTKFilter(path)(context.Background(), "pytest; echo bad", input); e == nil {
		t.Fatal("accepted arbitrary filter")
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	p := t.TempDir()
	if e := os.Chmod(p, 0700); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestConcurrentCaptureIsIdempotent(t *testing.T) {
	root := privateDir(t)
	raw := Result{Stdout: []byte("same native output"), ExitCode: 1}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := Present(context.Background(), root, raw, Policy{}, nil); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	files, e := os.ReadDir(root)
	if e != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, e)
	}
}
func TestCaptureRejectsUnsafeRootAndOversized(t *testing.T) {
	root := privateDir(t)
	if e := os.Chmod(root, 0755); e != nil {
		t.Fatal(e)
	}
	if _, e := Present(context.Background(), root, Result{}, Policy{}, nil); e == nil {
		t.Fatal("accepted public root")
	}
	root = privateDir(t)
	if _, e := Present(context.Background(), root, Result{Stdout: make([]byte, maxRawBytes+1)}, Policy{}, nil); e == nil {
		t.Fatal("accepted oversized raw")
	}
}

func TestRTKFilterDiagnosticFallsBack(t *testing.T) {
	root := privateDir(t)
	path := filepath.Join(root, "fake-rtk-warning")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'filtered'\nprintf 'filter diagnostic' >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	raw := Result{Stdout: []byte("complete native output")}
	r, err := Present(context.Background(), root, raw, Policy{true, 1, "pytest"}, RTKFilter(path))
	if err != nil || r.Compacted || !bytes.Equal(r.Stdout, raw.Stdout) || r.ExitCode != raw.ExitCode {
		t.Fatalf("diagnostic must retain raw output: %+v %v", r, err)
	}
}
