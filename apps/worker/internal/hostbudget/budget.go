// Package hostbudget adds an opt-in local host preflight to the existing run budget.
// It does not provide a reservation or enforce a filesystem quota.
package hostbudget

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

type StartBudget interface {
	CheckRunStart(context.Context, string) (bool, string, error)
}
type Budget struct {
	upstream StartBudget
	path     string
	gib      int
}

func New(upstream StartBudget, path string, gib int, runtime string) (*Budget, error) {
	if upstream == nil || !filepath.IsAbs(path) || gib < 1 || gib > 50 || runtime != "local" {
		return nil, errors.New("host budget requires upstream budget, absolute executable, 1-50 GiB and local runtime")
	}
	return &Budget{upstream, path, gib}, nil
}
func (b *Budget) CheckRunStart(ctx context.Context, id string) (bool, string, error) {
	ok, reason, err := b.upstream.CheckRunStart(ctx, id)
	if err != nil || !ok {
		return ok, reason, err
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err = exec.CommandContext(probe, b.path, "check", strconv.Itoa(b.gib)).Run()
	if err == nil {
		return true, "", nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 75 {
		return false, "host storage or I/O admission denied", nil
	}
	return false, "", fmt.Errorf("host budget probe failed: %w", err)
}
