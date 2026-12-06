package runtimes

// This is deliberately test-only. Synthetic keys, version policy and state
// belong to the disposable fixture; none establish production trust.
import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

type installerFixtureState struct {
	Generation       NuOSGenerationState
	ConfirmedVersion uint64
	PendingVersion   uint64
	FixtureID        string
}
type installerFixtureReceipt struct {
	FixtureID string
	Action    string
	Revision  uint64
	Candidate string
	Version   uint64
	Signature []byte
}

func (r installerFixtureReceipt) signingBytes() []byte {
	r.Signature = nil
	raw, err := json.Marshal(r)
	if err != nil {
		panic(err)
	}
	return append([]byte("nuos/test-only/installer-receipt/v1\x00"), raw...)
}

type installerFixture struct {
	dir string
	key ed25519.PublicKey
	id  string
}
type installerFixtureChild struct {
	Dir     string
	Key     ed25519.PublicKey
	ID      string
	Receipt installerFixtureReceipt
	Point   string
}

func newInstallerFixture(t *testing.T) (installerFixture, func(string, uint64, string, uint64) installerFixtureReceipt) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 16)
	if _, err = rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	f := installerFixture{dir: t.TempDir(), key: pub, id: hex.EncodeToString(nonce)}
	initial := installerFixtureState{Generation: NuOSGenerationState{Revision: 1, Confirmed: strings.Repeat("a", 64)}, ConfirmedVersion: 1, FixtureID: f.id}
	raw, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.dir, "state.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return f, func(action string, revision uint64, candidate string, version uint64) installerFixtureReceipt {
		r := installerFixtureReceipt{FixtureID: f.id, Action: action, Revision: revision, Candidate: candidate, Version: version}
		r.Signature = ed25519.Sign(priv, r.signingBytes())
		return r
	}
}
func (f installerFixture) load() (installerFixtureState, error) {
	var state installerFixtureState
	raw, err := os.ReadFile(filepath.Join(f.dir, "state.json"))
	if err != nil {
		return state, err
	}
	if err = json.Unmarshal(raw, &state); err != nil {
		return state, err
	}
	if state.FixtureID != f.id || state.ConfirmedVersion == 0 ||
		(state.Generation.Pending == "" && state.PendingVersion != 0) ||
		(state.Generation.Pending != "" && state.PendingVersion <= state.ConfirmedVersion) {
		return state, fmt.Errorf("invalid fixture state")
	}
	return state, nil
}
func (f installerFixture) read(t *testing.T) installerFixtureState {
	t.Helper()
	s, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func (f installerFixture) apply(r installerFixtureReceipt, point string) error {
	if point != "" && point != "before-rename" && point != "after-rename" {
		return fmt.Errorf("unknown interruption point")
	}
	if r.FixtureID != f.id || len(f.key) != ed25519.PublicKeySize || !ed25519.Verify(f.key, r.signingBytes(), r.Signature) {
		return fmt.Errorf("untrusted fixture receipt")
	}
	lock, err := os.OpenFile(filepath.Join(f.dir, "state.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	state, err := f.load()
	if err != nil {
		return err
	}
	switch r.Action {
	case "stage":
		if r.Version <= state.ConfirmedVersion {
			return fmt.Errorf("fixture downgrade")
		}
	case "observe-boot", "confirm", "rollback":
		if r.Version != state.PendingVersion || r.Version == 0 {
			return fmt.Errorf("wrong pending version")
		}
	default:
		return fmt.Errorf("unknown fixture action")
	}
	plan, err := PlanNuOSGenerationTransition(state.Generation, NuOSGenerationRequest{ExpectedRevision: r.Revision, Action: r.Action, Candidate: r.Candidate, Healthy: r.Action == "confirm"})
	if err != nil {
		return err
	}
	if plan.ExecutionAuthorized {
		return fmt.Errorf("planner unexpectedly granted execution")
	}
	state.Generation = plan.Next
	switch r.Action {
	case "stage":
		state.PendingVersion = r.Version
	case "confirm":
		state.ConfirmedVersion = r.Version
		state.PendingVersion = 0
	case "rollback":
		state.PendingVersion = 0
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(f.dir, "pending-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if _, err = temp.Write(raw); err != nil {
		return err
	}
	if err = temp.Sync(); err != nil {
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if point == "before-rename" {
		os.Exit(73)
	}
	if err = os.Rename(temp.Name(), filepath.Join(f.dir, "state.json")); err != nil {
		return err
	}
	// Interruption here tests process termination, not physical power-loss durability.
	if point == "after-rename" {
		os.Exit(73)
	}
	dir, err := os.Open(f.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
