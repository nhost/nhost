package oauth2_test

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/nhost/nhost/services/auth/go/oauth2"
	"github.com/nhost/nhost/services/auth/go/oauth2/mock"
	"go.uber.org/mock/gomock"
)

func TestDeleteExpiredRecords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
	}{
		{name: "success", err: nil},
		{name: "continues after cleanup errors", err: errors.New("cleanup failed")}, //nolint:err113
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := mock.NewMockDBClient(gomock.NewController(t))
			gomock.InOrder(
				db.EXPECT().DeleteExpiredOAuth2AuthRequests(gomock.Any()).Return(tt.err),
				db.EXPECT().DeleteExpiredOAuth2AuthorizationCodes(gomock.Any()).Return(tt.err),
				db.EXPECT().DeleteExpiredOAuth2RefreshTokens(gomock.Any()).Return(tt.err),
				db.EXPECT().DeleteOrphanedOAuth2Grants(gomock.Any()).Return(tt.err),
			)
			provider := oauth2.NewProvider(db, nil, nil, nil, oauth2.Config{}, nil)
			provider.DeleteExpiredRecords(t.Context(), slog.New(slog.DiscardHandler))
		})
	}
}
