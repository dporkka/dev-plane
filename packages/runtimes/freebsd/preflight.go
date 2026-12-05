// Package freebsd provides read-only capability discovery for a future native
// workspace provider. A successful probe is not authorization to execute work.
package freebsd

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const MinimumAvailableBytes int64 = 20 << 30
const MaximumPoolCapacity = 80

type Facts struct {
	PoolCapacity      int   `json:"pool_capacity_percent"`
	AvailableBytes    int64 `json:"available_bytes"`
	Racct             bool  `json:"racct_enabled"`
	Host              bool  `json:"not_jailed"`
	WorkspaceWritable bool  `json:"workspace_writable"`
	SnapshotPresent   bool  `json:"template_snapshot_present"`
}

// Validate checks pilot prerequisites, not runtime isolation or provenance.
func (f Facts) Validate() error {
	switch {
	case !f.Host:
		return fmt.Errorf("probe requires an unjailed host")
	case !f.Racct:
		return fmt.Errorf("resource accounting disabled")
	case f.PoolCapacity < 0 || f.PoolCapacity >= MaximumPoolCapacity:
		return fmt.Errorf("pool utilization outside pilot limit")
	case f.AvailableBytes < MinimumAvailableBytes:
		return fmt.Errorf("insufficient workspace capacity")
	case !f.WorkspaceWritable:
		return fmt.Errorf("workspace dataset is read-only")
	case !f.SnapshotPresent:
		return fmt.Errorf("template snapshot not present")
	}
	return nil
}

type runCommand func(context.Context, string, ...string) (string, error)

var component = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// Probe performs only read-only queries using absolute system tool paths.
// Its output is advisory and must be refreshed inside a future admission broker.
func Probe(ctx context.Context, workspace, snapshot string) (Facts, error) {
	return probe(ctx, runtime.GOOS, workspace, snapshot, func(ctx context.Context, path string, args ...string) (string, error) {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(c, path, args...)
		cmd.Env = []string{"PATH=/sbin:/bin:/usr/sbin:/usr/bin", "LC_ALL=C"}
		out, err := cmd.Output()
		return string(out), err
	})
}

func probe(ctx context.Context, goos, workspace, snapshot string, run runCommand) (Facts, error) {
	var f Facts
	if goos != "freebsd" {
		return f, fmt.Errorf("native FreeBSD host required")
	}
	parts := strings.Split(workspace, "/")
	if len(parts) != 3 || !component.MatchString(parts[0]) || parts[1] != "factory" || parts[2] != "workspaces" {
		return f, fmt.Errorf("expected pool/factory/workspaces")
	}
	prefix := parts[0] + "/factory/templates/"
	if !strings.HasPrefix(snapshot, prefix) {
		return f, fmt.Errorf("snapshot must reside in sibling template dataset")
	}
	names := strings.Split(strings.TrimPrefix(snapshot, prefix), "@")
	if len(names) != 2 || !component.MatchString(names[0]) || !component.MatchString(names[1]) {
		return f, fmt.Errorf("invalid template snapshot")
	}
	query := func(path string, args ...string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		out, err := run(ctx, path, args...)
		if err != nil {
			return "", fmt.Errorf("%s %s: %w", path, args[0], err)
		}
		return strings.TrimSpace(out), nil
	}
	readBool := func(path, yes, no string, args ...string) (bool, error) {
		value, err := query(path, args...)
		if err != nil {
			return false, err
		}
		switch value {
		case yes:
			return true, nil
		case no:
			return false, nil
		default:
			return false, fmt.Errorf("unexpected value for %s", args[len(args)-1])
		}
	}
	var err error
	f.Host, err = readBool("/sbin/sysctl", "0", "1", "-n", "security.jail.jailed")
	if err != nil {
		return f, err
	}
	f.Racct, err = readBool("/sbin/sysctl", "1", "0", "-n", "kern.racct.enable")
	if err != nil {
		return f, err
	}
	capacity, err := query("/sbin/zpool", "list", "-Hp", "-o", "capacity", parts[0])
	if err != nil {
		return f, err
	}
	f.PoolCapacity, err = strconv.Atoi(capacity)
	if err != nil || f.PoolCapacity < 0 || f.PoolCapacity > 100 {
		return f, fmt.Errorf("invalid pool capacity")
	}
	available, err := query("/sbin/zfs", "get", "-Hp", "-o", "value", "available", workspace)
	if err != nil {
		return f, err
	}
	f.AvailableBytes, err = strconv.ParseInt(available, 10, 64)
	if err != nil || f.AvailableBytes < 0 {
		return f, fmt.Errorf("invalid available bytes")
	}
	f.WorkspaceWritable, err = readBool("/sbin/zfs", "off", "on", "get", "-Hp", "-o", "value", "readonly", workspace)
	if err != nil {
		return f, err
	}
	found, err := query("/sbin/zfs", "list", "-Hp", "-t", "snapshot", "-o", "name", snapshot)
	if err != nil {
		return f, err
	}
	if found != snapshot {
		return f, fmt.Errorf("template snapshot mismatch")
	}
	f.SnapshotPresent = true
	return f, nil
}
