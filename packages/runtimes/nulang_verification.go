package runtimes

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultNulangVerificationPollInterval = 250 * time.Millisecond
	maxNulangDurableLogChunkBytes         = 64 * 1024
	nulangCancelTimeout                   = 5 * time.Second
	nulangStartAckTimeout                 = 5 * time.Second
)

// ErrNulangStartOutcomeUnknown means the command may have been accepted remotely.
// Do not replay or assume it stopped. A server-side read-only lookup by request
// identity is required to reconcile a lost start acknowledgement.
var ErrNulangStartOutcomeUnknown = errors.New("nulang durable start outcome unknown")
var ErrNulangCancellationUnconfirmed = errors.New("nulang durable cancellation unconfirmed")

// NulangVerificationProvider is the verifier-facing Nulang runtime adapter.
// It preserves unary execution for short commands and uses Nulang Cloud's
// durable execution jobs for commands whose timeout exceeds the unary RPC
// ceiling. Tenant authority is always carried explicitly on internal requests.
type NulangVerificationProvider struct {
	*NulangCloudProvider
	tenant       string
	pollInterval time.Duration
}

// NewNulangVerificationProvider copies the base provider before binding tenant
// authority so separate verification sessions cannot change one another.
func NewNulangVerificationProvider(base *NulangCloudProvider, tenant string) (*NulangVerificationProvider, error) {
	if base == nil || base.RemoteProvider == nil {
		return nil, errors.New("nulang verification provider requires a base provider")
	}
	tenant = strings.TrimSpace(tenant)
	if tenant == "" {
		return nil, errors.New("nulang verification provider requires an explicit tenant")
	}
	if base.tenant != "" {
		return nil, errors.New("nulang verification provider requires an unbound base provider")
	}
	if base.client == nil {
		return nil, errors.New("nulang verification provider requires an HTTP client")
	}

	bound := *base
	remote := *base.RemoteProvider
	bound.RemoteProvider = &remote
	bound.tenant = tenant
	bound.client = bound.wrapHTTPClient(base.client)

	return &NulangVerificationProvider{
		NulangCloudProvider: &bound,
		tenant:              tenant,
		pollInterval:        defaultNulangVerificationPollInterval,
	}, nil
}

type nulangExecJobState string

const (
	nulangExecJobQueued      nulangExecJobState = "queued"
	nulangExecJobRunning     nulangExecJobState = "running"
	nulangExecJobSucceeded   nulangExecJobState = "succeeded"
	nulangExecJobFailed      nulangExecJobState = "failed"
	nulangExecJobCancelled   nulangExecJobState = "cancelled" //nolint:misspell // Cloud durable job wire state.
	nulangExecJobTimedOut    nulangExecJobState = "timed_out"
	nulangExecJobInterrupted nulangExecJobState = "interrupted"
)

type nulangStartExecJobRequest struct {
	RequestID      string            `json:"request_id"`
	Args           []string          `json:"args"`
	Dir            string            `json:"dir,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	TimeoutSeconds int64             `json:"timeout_seconds"`
}

type nulangExecJob struct {
	JobID         string             `json:"job_id"`
	RequestID     string             `json:"request_id"`
	State         nulangExecJobState `json:"state"`
	Stdout        string             `json:"stdout"`
	Stderr        string             `json:"stderr"`
	ExitCode      *int               `json:"exit_code,omitempty"`
	DurationMS    int64              `json:"duration_ms"`
	LogsTruncated bool               `json:"logs_truncated"`
}

type nulangExecJobLogs struct {
	JobID            string             `json:"job_id"`
	State            nulangExecJobState `json:"state"`
	StdoutBase64     string             `json:"stdout_base64"`
	StderrBase64     string             `json:"stderr_base64"`
	NextStdoutOffset uint64             `json:"next_stdout_offset"`
	NextStderrOffset uint64             `json:"next_stderr_offset"`
	Complete         bool               `json:"complete"`
	Truncated        bool               `json:"truncated"`
}

type nulangCancelExecJobRequest struct {
	RequestID string `json:"request_id"`
}

// ExecuteCommand routes short verifier commands through the existing unary
// RPC and long verifier commands through durable start/log/status/cancel.
func (p *NulangVerificationProvider) ExecuteCommand(ctx context.Context, sessionID string, cmd Command) (*CommandResult, error) {
	timeout := cmd.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if timeout <= nulangMaxExecTimeout {
		return p.NulangCloudProvider.ExecuteCommand(ctx, sessionID, cmd)
	}
	return p.executeDurableCommand(ctx, sessionID, cmd, timeout)
}

func (p *NulangVerificationProvider) executeDurableCommand(ctx context.Context, sessionID string, cmd Command, timeout time.Duration) (_ *CommandResult, retErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command, args, err := normalizeNulangCommand(cmd)
	if err != nil {
		return nil, err
	}
	argv := append([]string{command}, args...)
	requestID, err := durableVerificationRequestID(sessionID, argv, cmd.Dir, cmd.Env, timeout)
	if err != nil {
		return nil, err
	}

	start := nulangStartExecJobRequest{
		RequestID:      requestID,
		Args:           argv,
		Dir:            cmd.Dir,
		Env:            cmd.Env,
		TimeoutSeconds: int64((timeout + time.Second - 1) / time.Second),
	}
	var job nulangExecJob
	path := "/workspaces/" + url.PathEscape(sessionID) + "/exec/jobs"
	// Once the start is in flight, retain a bounded acknowledgement window
	// even if the caller cancels. Otherwise cancellation loses the only job ID.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ackCtx, ackCancel := context.WithTimeout(context.WithoutCancel(ctx), nulangStartAckTimeout)
	err = p.doJSON(ackCtx, http.MethodPost, path, start, &job, requestID)
	ackCancel()
	if err != nil {
		if errors.Is(err, ErrCircuitOpen) || errors.Is(err, ErrSessionNotFound) {
			return nil, errors.Join(ctx.Err(), fmt.Errorf("start durable Nulang command: %w", err))
		}
		return nil, errors.Join(ctx.Err(), fmt.Errorf("%w (request %s): %w", ErrNulangStartOutcomeUnknown, requestID, err))
	}
	if strings.TrimSpace(job.JobID) == "" {
		return nil, errors.Join(ctx.Err(), fmt.Errorf("%w (request %s): empty job id", ErrNulangStartOutcomeUnknown, requestID))
	}
	jobID := job.JobID
	// The remote job ID is now known. All cancellation paths (including
	// status reads) must preserve an unconfirmed cancellation error.
	defer func() {
		if ctx.Err() != nil && retErr != nil {
			retErr = errors.Join(retErr, p.cancelDurableJob(sessionID, jobID, requestID))
		}
	}()

	var stdout, stderr strings.Builder
	var stdoutOffset, stderrOffset uint64
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		logsPath := fmt.Sprintf(
			"/workspaces/%s/exec/jobs/%s/logs?stdout_offset=%d&stderr_offset=%d&max_bytes=%d",
			url.PathEscape(sessionID), url.PathEscape(job.JobID), stdoutOffset, stderrOffset, maxNulangDurableLogChunkBytes,
		)
		var logs nulangExecJobLogs
		if err := p.doJSON(ctx, http.MethodGet, logsPath, nil, &logs, ""); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("read durable Nulang exec logs: %w", err)
		}
		stdoutChunk, err := base64.StdEncoding.DecodeString(logs.StdoutBase64)
		if err != nil {
			return nil, fmt.Errorf("decode durable Nulang stdout: %w", err)
		}
		stderrChunk, err := base64.StdEncoding.DecodeString(logs.StderrBase64)
		if err != nil {
			return nil, fmt.Errorf("decode durable Nulang stderr: %w", err)
		}
		stdout.Write(stdoutChunk)
		stderr.Write(stderrChunk)
		if logs.NextStdoutOffset < stdoutOffset || logs.NextStderrOffset < stderrOffset {
			return nil, errors.New("durable Nulang log offsets moved backwards")
		}
		stdoutOffset = logs.NextStdoutOffset
		stderrOffset = logs.NextStderrOffset

		if logs.Complete {
			break
		}
		interval := p.pollInterval
		if interval <= 0 {
			interval = defaultNulangVerificationPollInterval
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	statusPath := "/workspaces/" + url.PathEscape(sessionID) + "/exec/jobs/" + url.PathEscape(job.JobID)
	if err := p.doJSON(ctx, http.MethodGet, statusPath, nil, &job, ""); err != nil {
		return nil, fmt.Errorf("read durable Nulang exec status: %w", err)
	}
	result := &CommandResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: -1,
		Duration: time.Duration(job.DurationMS) * time.Millisecond,
	}
	if job.ExitCode != nil {
		result.ExitCode = *job.ExitCode
	}

	switch job.State {
	case nulangExecJobSucceeded, nulangExecJobFailed:
		return result, nil
	case nulangExecJobTimedOut:
		return nil, fmt.Errorf("%w after %s", ErrCommandTimeout, timeout)
	case nulangExecJobCancelled:
		return nil, errors.New("durable Nulang exec was canceled")
	case nulangExecJobInterrupted:
		return nil, errors.New("durable Nulang exec was interrupted by runtime restart")
	default:
		return nil, fmt.Errorf("durable Nulang exec completed logs in non-terminal state %q", job.State)
	}
}

func (p *NulangVerificationProvider) cancelDurableJob(sessionID, jobID, startRequestID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), nulangCancelTimeout)
	defer cancel()
	requestID := "cancel:" + startRequestID
	path := "/workspaces/" + url.PathEscape(sessionID) + "/exec/jobs/" + url.PathEscape(jobID) + "/cancel"
	var ignored nulangExecJob
	if err := p.doJSON(ctx, http.MethodPost, path, nulangCancelExecJobRequest{RequestID: requestID}, &ignored, requestID); err != nil {
		return fmt.Errorf("%w (job %s): %v", ErrNulangCancellationUnconfirmed, jobID, err)
	}
	if ignored.JobID != jobID {
		return fmt.Errorf("%w: cancellation response job mismatch", ErrNulangCancellationUnconfirmed)
	}
	switch ignored.State {
	case nulangExecJobSucceeded, nulangExecJobFailed, nulangExecJobCancelled, nulangExecJobTimedOut, nulangExecJobInterrupted:
		return nil
	default:
		return fmt.Errorf("%w (job %s): nonterminal response", ErrNulangCancellationUnconfirmed, jobID)
	}
}

func durableVerificationRequestID(sessionID string, argv []string, dir string, env map[string]string, timeout time.Duration) (string, error) {
	payload := struct {
		SessionID string            `json:"session_id"`
		Args      []string          `json:"args"`
		Dir       string            `json:"dir"`
		Env       map[string]string `json:"env"`
		TimeoutNS int64             `json:"timeout_ns"`
	}{
		SessionID: sessionID,
		Args:      argv,
		Dir:       dir,
		Env:       env,
		TimeoutNS: timeout.Nanoseconds(),
	}
	bytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode durable verification identity: %w", err)
	}
	digest := sha256.Sum256(bytes)
	return "verify:" + hex.EncodeToString(digest[:16]), nil
}

var _ Provider = (*NulangVerificationProvider)(nil)
