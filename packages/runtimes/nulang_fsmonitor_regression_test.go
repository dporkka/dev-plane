package runtimes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStagedCheckoutDisablesInheritedFsmonitor(t *testing.T) {
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[core]\n\tfsmonitor = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	source := initLocalSourceRepo(t)
	head := gitOutputLocalSource(t, source, "rev-parse", "HEAD")
	repo, _, cleanup, err := prepareNulangLocalCheckout(context.Background(), source, head, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	got, err := exec.Command("git", "-C", repo, "config", "--local", "--get", "core.fsmonitor").Output()
	if err != nil || string(got) != "false\n" {
		t.Fatalf("staging must persist fsmonitor=false: %q %v", got, err)
	}
	if err := createRepositoryTar(repo, filepath.Join(t.TempDir(), "repo.tar")); err != nil {
		t.Fatal(err)
	}
}
