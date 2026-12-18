package knowledge_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	"go.uber.org/mock/gomock"
)

var errInventory = errors.New(marker)

func TestWatchAutoEmbeddings(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc, err := knowledge.NewService("http://hasura.invalid/graphql", nil, nil)
		if err != nil {
			t.Fatal(err)
		}

		admin := mock.NewMockembeddingInventory(gomock.NewController(t))

		var calls atomic.Int32

		admin.EXPECT().
			AutoEmbeddingSources(gomock.Any(), "default").
			Do(func(ctx context.Context, _ string) {
				calls.Add(1)

				if _, ok := ctx.Deadline(); !ok {
					t.Error("unbounded refresh")
				}
			}).
			Return(nil, errInventory).
			Times(3)

		var logs bytes.Buffer

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go svc.WatchAutoEmbeddings(ctx, admin, slog.New(slog.NewTextHandler(&logs, nil)))

		synctest.Wait()

		if calls.Load() != 1 {
			t.Fatal("no startup refresh")
		}

		svc.InvalidateAutoEmbeddings()
		synctest.Wait()

		if calls.Load() != 2 {
			t.Fatal("no webhook refresh")
		}

		// The synctest clock advances without waiting for wall time.
		<-time.After(time.Minute)
		synctest.Wait()
		cancel()
		synctest.Wait()

		if calls.Load() != 3 || strings.Contains(logs.String(), marker) {
			t.Fatal("missing reconciliation or unsafe logging")
		}
	})
}
