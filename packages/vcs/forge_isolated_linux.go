//go:build linux

package vcs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const isolatedForgeOutputLimit = 1024 * 1024

// IsolatedForgeRefReader binds a read-only, anonymous HTTPS transport to an
// operator-configured exact scope. It accepts no caller-supplied Git config,
// environment or credentials. Private repositories need a separately
// reviewed credential boundary. The binary path must be operator-trusted.
type IsolatedForgeRefReader struct {
	scope  ForgeRefScope
	reader *GitForgeRefReader
}

func NewIsolatedForgeRefReader(scope ForgeRefScope, gitPath string, deadline time.Duration) (*IsolatedForgeRefReader, error) {
	if !validForgeScope(scope) || !filepath.IsAbs(gitPath) || deadline <= 0 || deadline > time.Minute {
		return nil, errors.New("invalid isolated forge configuration")
	}
	info, err := os.Stat(gitPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return nil, errors.New("invalid trusted git executable")
	}
	runner := &isolatedForgeRunner{path: gitPath, deadline: deadline, scope: scope}
	return &IsolatedForgeRefReader{scope: scope, reader: NewGitForgeRefReader(runner)}, nil
}

func (r *IsolatedForgeRefReader) ReadRefs(ctx context.Context, scope ForgeRefScope, refs []string, env map[string]string) (ForgeRefObservation, error) {
	if r == nil || r.reader == nil || scope != r.scope || len(env) != 0 {
		return ForgeRefObservation{}, errors.New("unbound forge scope or environment")
	}
	return r.reader.ReadRefs(ctx, scope, refs, nil)
}

type isolatedForgeRunner struct {
	path     string
	deadline time.Duration
	scope    ForgeRefScope
	private  *privateForgeCredential
}

type boundedForgeBuffer struct {
	buf    bytes.Buffer
	cancel context.CancelFunc
}

func (b *boundedForgeBuffer) Write(p []byte) (int, error) {
	if len(p) > isolatedForgeOutputLimit-b.buf.Len() {
		b.cancel()
		return 0, errors.New("forge output limit exceeded")
	}
	return b.buf.Write(p)
}

var _ io.Writer = (*boundedForgeBuffer)(nil)

func (r *isolatedForgeRunner) Run(ctx context.Context, c Command) (CommandResult, error) {
	if c.Name != "git" || c.Dir != "" || len(c.Env) != 0 || len(c.Args) < 7 || strings.Join(c.Args[:5], " ") != "-c http.followRedirects=false ls-remote --refs --" || c.Args[5] != r.scope.URL {
		return CommandResult{}, errors.New("invalid isolated forge command")
	}
	if _, err := requestedForgeRefs(c.Args[6:]); err != nil {
		return CommandResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, r.deadline)
	defer cancel()
	root := ""
	if r.private != nil {
		// Keep credential configuration off persistent disk on Linux.
		// Fail closed if the expected tmpfs is not available.
		var fs syscall.Statfs_t
		if syscall.Statfs("/dev/shm", &fs) != nil || fs.Type != 0x01021994 {
			return CommandResult{}, errors.New("private forge tmpfs unavailable")
		}
		root = "/dev/shm"
	}
	dir, err := os.MkdirTemp(root, "nuggit-ref-")
	if err != nil {
		return CommandResult{}, errors.New("isolated forge workspace unavailable")
	}
	defer func() { _ = os.RemoveAll(dir) }()
	global := "/dev/null"
	prefix := []string{"-c", "credential.helper=", "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "http.sslVerify=true"}
	if r.private != nil {
		global = filepath.Join(dir, "credential.config")
		// Validated bearer alphabet excludes Git config syntax and whitespace.
		// The credential never appears in argv, environment, or returned errors.
		if err := os.WriteFile(global, []byte("[http]\n\textraHeader = Authorization: Bearer "+r.private.bearer+"\n"), 0600); err != nil {
			return CommandResult{}, errors.New("private forge credential setup failed")
		}
		if r.private.caFile != "" {
			prefix = append(prefix, "-c", "http.sslCAInfo="+r.private.caFile)
		}
	}
	args := append(prefix, c.Args...)
	cmd := exec.CommandContext(ctx, r.path, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + global, "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_COUNT=0", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = time.Second
	stdout, stderr := &boundedForgeBuffer{cancel: cancel}, &boundedForgeBuffer{cancel: cancel}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil || ctx.Err() != nil {
		return CommandResult{}, errors.New("isolated forge subprocess failed")
	}
	return CommandResult{Stdout: stdout.buf.String()}, nil
}
