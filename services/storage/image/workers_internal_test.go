package image

import (
	"runtime"
	"testing"
)

func TestDefaultWorkers(t *testing.T) {
	t.Parallel()

	if got, want := DefaultWorkers(), 2*runtime.GOMAXPROCS(0); got != want {
		t.Errorf("DefaultWorkers() = %d; want %d", got, want)
	}

	for _, tc := range []struct {
		name          string
		workers, want int
	}{
		{"zero uses the default", 0, DefaultWorkers()},
		{"negative uses the default", -1, DefaultWorkers()},
		{"explicit count is kept", 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			transformer := NewTransformer(tc.workers, DefaultMaxImageDimension, DefaultMaxBlurSigma)
			if got := cap(transformer.workers); got != tc.want {
				t.Errorf(
					"NewTransformer(%d) has %d worker slots; want %d",
					tc.workers,
					got,
					tc.want,
				)
			}
		})
	}
}
