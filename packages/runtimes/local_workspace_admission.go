package runtimes

import "context"

type localWorkspaceAdmissionKey struct{}
type localWorkspaceAdmission struct{ runID, workspaceID string }

// WithLocalWorkspaceAdmission carries the trusted worker admission scope
// through the executor; it is not an independent authority or a lease grant.
func WithLocalWorkspaceAdmission(ctx context.Context, runID, workspaceID string) context.Context {
	return context.WithValue(ctx, localWorkspaceAdmissionKey{}, localWorkspaceAdmission{runID, workspaceID})
}

func LocalWorkspaceAdmission(ctx context.Context) (runID, workspaceID string, ok bool) {
	scope, ok := ctx.Value(localWorkspaceAdmissionKey{}).(localWorkspaceAdmission)
	return scope.runID, scope.workspaceID, ok
}
