package dockercompose_test

import (
	"testing"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/dockercompose"
)

func TestPrepareEngineStandalone(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := dockercompose.PrepareEngine(
		t.Context(), new(model.ConfigConfig), "dev", 1337, false, t.TempDir(),
		dockercompose.ExposePorts{Auth: 4000}, "",
	)
	if err != nil {
		t.Fatal(err)
	}
}
