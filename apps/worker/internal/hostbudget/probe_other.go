//go:build !unix

package hostbudget

import (
	"context"
	"errors"
)

func runProbe(ctx context.Context, path string, args ...string) error {
	return errors.New("host budget probe requires Unix process-group cancellation")
}
