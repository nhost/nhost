package server

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/nhost/nhost/services/storage/clamd"
	"github.com/nhost/nhost/services/storage/controller"
)

type dummyAntivirus struct{}

func (d *dummyAntivirus) ScanReader(_ context.Context, _ io.ReaderAt) *controller.APIError {
	return nil
}

type clamavWrapper struct {
	clamav *clamd.Client
}

func (c *clamavWrapper) ScanReader(ctx context.Context, r io.ReaderAt) *controller.APIError {
	err := c.clamav.InStream(ctx, r)

	virusFoundErr := &clamd.VirusFoundError{} //nolint:exhaustruct
	switch {
	case errors.As(err, &virusFoundErr):
		err := controller.ForbiddenError(
			err,
			err.Error(),
		)
		err.SetData("virus", virusFoundErr.Name)

		return err
	case err != nil:
		return controller.InternalServerError(err)
	}

	return nil
}

//nolint:ireturn // Selects between two antivirus implementations.
func getAv(addr string) (controller.Antivirus, error) {
	if addr == "" {
		return &dummyAntivirus{}, nil
	}

	c, err := clamd.NewClient(addr)
	if err != nil {
		return nil, fmt.Errorf("creating ClamAV client: %w", controller.InternalServerError(err))
	}

	return &clamavWrapper{clamav: c}, nil
}
