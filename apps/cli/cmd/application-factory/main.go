// application-factory compiles a bounded application manifest into a read-only plan.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"syscall"

	"github.com/ai-dev-control-plane/cli/stackadvisor"
	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
)

const maxManifestBytes = factoryspec.MaxManifestBytes

type Manifest = factoryspec.Manifest
type Step = factoryspec.Step
type Plan = factoryspec.Plan

var slug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func capabilityDependencies() map[string][]string { return factoryspec.CapabilityDependencies() }
func plan(r io.Reader) (Plan, error)              { return factoryspec.PlanManifest(r) }

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 2 && args[0] == "verify-foundation" {
		root, err := os.OpenRoot(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		result, err := verifyFoundationPins(rootedFoundationFS{root})
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}

	if len(args) == 1 && args[0] == "stack-options" {
		return json.NewEncoder(out).Encode(stackadvisor.Options())
	}
	if len(args) == 2 && args[0] == "stack-advise" {
		return stackadvisor.Encode(out, in, args[1])
	}

	if len(args) == 2 && args[0] == "discover-private" {
		result, err := discoverPrivateRegistry(in, args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}

	if len(args) == 2 && args[0] == "native-tokens" {
		return writeNativeTokens(args[1], out)
	}
	if len(args) == 4 && args[0] == "plan-target" {
		matrix, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = matrix.Close() }()
		result, err := planTarget(in, matrix, args[2], args[3])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}
	if len(args) == 1 && args[0] == "capabilities" {
		return json.NewEncoder(out).Encode(capabilityCatalog())
	}
	if len(args) == 6 && args[0] == "verified-lifecycle" {
		baseline, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = baseline.Close() }()
		receipt, err := openReceipt(args[2])
		if err != nil {
			return err
		}
		defer func() { _ = receipt.Close() }()
		report, err := verifiedLifecycle(context.Background(), baseline, in, receipt, args[3], args[4], args[5])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	if len(args) == 2 && args[0] == "lifecycle" {
		baseline, err := openReceipt(args[1])
		if err != nil {
			return fmt.Errorf("open baseline manifest: %w", err)
		}
		defer func() { _ = baseline.Close() }()
		result, err := lifecycle(baseline, in)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	}
	if len(args) == 3 && args[0] == "resolve-private-source" {
		policy, err := sourcePolicyFile(args[1])
		if err != nil {
			return err
		}
		dir, err := resolvePrivateSource(context.Background(), policy, githubSourceAPI{}, args[2])
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintln(out, dir); err != nil {
			if cleanupErr := os.RemoveAll(dir); cleanupErr != nil {
				return errors.Join(err, cleanupErr)
			}
			return err
		}
		return nil
	}

	if len(args) == 5 && args[0] == "handoff" {
		receipt, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = receipt.Close() }()
		result, err := handoff(context.Background(), in, receipt, args[2], args[3], args[4])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	}

	if len(args) == 2 && args[0] == "generate" {
		receipt, err := generate(in, args[1])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(receipt); err != nil {
			if cleanupErr := os.RemoveAll(receipt.Workspace); cleanupErr != nil {
				return errors.Join(err, fmt.Errorf("remove generated workspace %s: %w", receipt.Workspace, cleanupErr))
			}
			return err
		}
		return nil
	}
	if len(args) == 1 && args[0] == "registry" {
		return json.NewEncoder(out).Encode(providerRegistry())
	}
	if len(args) != 1 || args[0] != "plan" {
		return fmt.Errorf("usage: application-factory verify-foundation <checkout> | stack-options | stack-advise <json|toml> | plan | plan-target <matrix-file> <sha256> <target> | registry | discover-private <sha256> | capabilities | native-tokens <json|typescript|license> | lifecycle <baseline-manifest> | verified-lifecycle <baseline-manifest> <receipt-file> <checkout> <repository-id> <candidate-sha> | generate <workspace-parent> | handoff <receipt-file> <checkout> <repository-id> <candidate-sha> | resolve-private-source <policy-file> <private-parent>")
	}
	p, err := plan(in)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(p)
}

func main() {
	// Convert a closed stdout pipe into a write error so run can clean up.
	signal.Ignore(syscall.SIGPIPE)
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
