package image

import "testing"

// NewTransformer's worker slots are private, so this stays white-box; the
// exported DefaultWorkers is tested in image_test.
func TestNewTransformerWorkers(t *testing.T) {
	t.Parallel()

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
