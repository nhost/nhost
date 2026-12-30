package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"golang.org/x/oauth2"
)

type EntraID struct {
	*oauth2.Config

	ProfileURL string
	authority  string
	keys       *entraKeyCache
}

func NewEntraIDProvider(
	clientID, clientSecret, authServerURL, tenant string,
	scopes []string,
) *Provider {
	baseURL := "https://login.microsoftonline.com/" + tenant + "/oauth2/v2.0"

	entraid := &EntraID{
		Config: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  authServerURL + "/signin/provider/entraid/callback",
			Scopes:       scopes,
			Endpoint: oauth2.Endpoint{ //nolint:exhaustruct
				AuthURL:  baseURL + "/authorize",
				TokenURL: baseURL + "/token",
			},
		},
		ProfileURL: "https://graph.microsoft.com/oidc/userinfo",
		authority:  entraAuthority(tenant),
		keys:       newEntraKeyCache(http.DefaultTransport),
	}

	return NewOauth2Provider(entraid)
}

// SetLogger reports failed signing-key refreshes to logger instead of
// slog.Default. Call it before serving requests. Use a logger without request
// attributes: a refresh can outlive the callback that triggered it.
func (a *EntraID) SetLogger(logger *slog.Logger) {
	a.keys.logger = logger
}

type entraidUser struct {
	Sub           string                 `json:"sub"`
	GivenName     string                 `json:"givenname"`
	FamilyName    string                 `json:"familyname"`
	Email         string                 `json:"email"`
	EmailVerified entraEmailVerification `json:"email_verified"`
}

// Only an omitted claim leaves the status Unknown. Graph's explicit null
// must block domain trust just like false, without claiming mailbox proof.
type entraEmailVerification oidc.EmailVerificationStatus

func (v *entraEmailVerification) UnmarshalJSON(data []byte) error {
	var verified bool
	if err := json.Unmarshal(data, &verified); err != nil {
		return fmt.Errorf("decoding Entra email verification: %w", err)
	}

	*v = entraEmailVerification(oidc.EmailVerificationFromBool(verified))

	return nil
}

func (a *EntraID) GetProfile(
	ctx context.Context,
	accessToken string,
	_ *string,
	_ map[string]any,
) (oidc.Profile, error) {
	var userProfile entraidUser
	if err := fetchOAuthProfile(
		ctx,
		a.ProfileURL,
		accessToken,
		&userProfile,
	); err != nil {
		return oidc.Profile{}, fmt.Errorf("EntraID API error: %w", err)
	}

	return oidc.Profile{
		ProviderUserID: userProfile.Sub,
		Email:          userProfile.Email,
		EmailVerified:  oidc.EmailVerificationStatus(userProfile.EmailVerified),
		Name:           userProfile.GivenName + " " + userProfile.FamilyName,
		Picture:        "",
	}, nil
}

func (a *EntraID) AuthCodeURL(
	state string,
	_ *api.ProviderSpecificParams,
	opts ...oauth2.AuthCodeOption,
) string {
	return a.Config.AuthCodeURL(state, opts...)
}
