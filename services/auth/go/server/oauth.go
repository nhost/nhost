package server

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/providers"
)

//nolint:cyclop
func getDefaultScopes(providerName api.SignInProvider) []string {
	switch providerName {
	case api.SignInProviderGoogle:
		return providers.DefaultGoogleScopes
	case api.SignInProviderDiscord:
		return providers.DefaultDiscordScopes
	case api.SignInProviderGithub:
		return providers.DefaultGithubScopes
	case api.SignInProviderApple:
		return providers.DefaultAppleScopes
	case api.SignInProviderLinkedin:
		return providers.DefaultLinkedInScopes
	case api.SignInProviderSpotify:
		return providers.DefaultSpotifyScopes
	case api.SignInProviderTwitch:
		return providers.DefaultTwitchScopes
	case api.SignInProviderGitlab:
		return providers.DefaultGitlabScopes
	case api.SignInProviderBitbucket:
		return providers.DefaultBitbucketScopes
	case api.SignInProviderWorkos:
		return providers.DefaultWorkOSScopes
	case api.SignInProviderAzuread:
		return providers.DefaultAzureadScopes
	case api.SignInProviderEntraid:
		return providers.DefaultEntraIDScopes
	case api.SignInProviderFacebook:
		return providers.DefaultFacebookScopes
	case api.SignInProviderWindowslive:
		return providers.DefaultWindowsliveScopes
	case api.SignInProviderStrava:
		return providers.DefaultStravaScopes
	case api.SignInProviderTwitter:
		return []string{}
	default:
		panic("Unknown OAuth2 provider: " + providerName)
	}
}

func getScopes(provider api.SignInProvider, scopes []string) []string {
	// clean the scopes in case of empty string
	var cleanedScopes []string

	for _, scope := range scopes {
		if scope != "" {
			cleanedScopes = append(cleanedScopes, scope)
		}
	}

	if len(cleanedScopes) > 0 {
		return cleanedScopes
	}

	return getDefaultScopes(provider)
}

//nolint:funlen,cyclop
func getOauth2Providers(
	ctx, refreshCtx context.Context,
	cfg *Config,
	logger *slog.Logger,
	deps buildDependencies,
) (providers.Map, error) {
	providersMap := make(providers.Map)

	if cfg.OAuth.Google.Enabled {
		providersMap["google"] = providers.NewGoogleProvider(
			cfg.OAuth.Google.ClientID,
			cfg.OAuth.Google.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderGoogle, cfg.OAuth.Google.Scope),
		)
	}

	if cfg.OAuth.GitHub.Enabled {
		providersMap["github"] = providers.NewGithubProvider(
			cfg.OAuth.GitHub.ClientID,
			cfg.OAuth.GitHub.ClientSecret,
			cfg.ServerURL,
			cfg.OAuth.GitHub.AuthorizationURL,
			cfg.OAuth.GitHub.TokenURL,
			cfg.OAuth.GitHub.UserProfileURL,
			getScopes(api.SignInProviderGithub, cfg.OAuth.GitHub.Scope),
		)
	}

	if cfg.OAuth.Apple.Enabled {
		clientSecret, err := providers.GenerateClientSecret(
			cfg.OAuth.Apple.TeamID,
			cfg.OAuth.Apple.KeyID,
			cfg.OAuth.Apple.ClientID,
			cfg.OAuth.Apple.PrivateKey,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to generate Apple client secret: %w", err)
		}

		providersMap["apple"], err = deps.appleOAuth(
			refreshCtx,
			cfg.OAuth.Apple.ClientID,
			clientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderApple, cfg.OAuth.Apple.Scope),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create Apple provider: %w", err)
		}
	}

	if cfg.OAuth.LinkedIn.Enabled {
		providersMap["linkedin"] = providers.NewLinkedInProvider(
			cfg.OAuth.LinkedIn.ClientID,
			cfg.OAuth.LinkedIn.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderLinkedin, cfg.OAuth.LinkedIn.Scope),
		)
	}

	if cfg.OAuth.Discord.Enabled {
		providersMap["discord"] = providers.NewDiscordProvider(
			cfg.OAuth.Discord.ClientID,
			cfg.OAuth.Discord.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderDiscord, cfg.OAuth.Discord.Scope),
		)
	}

	if cfg.OAuth.Spotify.Enabled {
		providersMap["spotify"] = providers.NewSpotifyProvider(
			cfg.OAuth.Spotify.ClientID,
			cfg.OAuth.Spotify.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderSpotify, cfg.OAuth.Spotify.Scope),
		)
	}

	if cfg.OAuth.Twitch.Enabled {
		providersMap["twitch"] = providers.NewTwitchProvider(
			cfg.OAuth.Twitch.ClientID,
			cfg.OAuth.Twitch.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderTwitch, cfg.OAuth.Twitch.Scope),
		)
	}

	if cfg.OAuth.GitLab.Enabled {
		providersMap["gitlab"] = providers.NewGitlabProvider(
			cfg.OAuth.GitLab.ClientID,
			cfg.OAuth.GitLab.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderGitlab, cfg.OAuth.GitLab.Scope),
		)
	}

	if cfg.OAuth.Bitbucket.Enabled {
		providersMap["bitbucket"] = providers.NewBitbucketProvider(
			cfg.OAuth.Bitbucket.ClientID,
			cfg.OAuth.Bitbucket.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderBitbucket, cfg.OAuth.Bitbucket.Scope),
		)
	}

	if cfg.OAuth.WorkOS.Enabled {
		providersMap["workos"] = providers.NewWorkosProvider(
			cfg.OAuth.WorkOS.ClientID,
			cfg.OAuth.WorkOS.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderWorkos, nil), // WorkOS does not expose a scope flag.
			cfg.OAuth.WorkOS.DefaultOrganization,
			cfg.OAuth.WorkOS.DefaultConnection,
			cfg.OAuth.WorkOS.DefaultDomain,
		)
	}

	if cfg.OAuth.AzureAD.Enabled {
		logger.WarnContext(
			ctx, "AzureAD provider is deprecated, use EntraID provider instead",
		)

		providersMap["azuread"] = providers.NewAzureadProvider(
			cfg.OAuth.AzureAD.ClientID,
			cfg.OAuth.AzureAD.ClientSecret,
			cfg.ServerURL,
			cfg.OAuth.AzureAD.Tenant,
			getScopes(api.SignInProviderAzuread, cfg.OAuth.AzureAD.Scope),
		)
	}

	if cfg.OAuth.EntraID.Enabled {
		providersMap["entraid"] = providers.NewEntraIDProvider(
			cfg.OAuth.EntraID.ClientID,
			cfg.OAuth.EntraID.ClientSecret,
			cfg.ServerURL,
			cfg.OAuth.EntraID.Tenant,
			getScopes(api.SignInProviderEntraid, cfg.OAuth.EntraID.Scope),
		)
	}

	if cfg.OAuth.Facebook.Enabled {
		providersMap["facebook"] = providers.NewFacebookProvider(
			cfg.OAuth.Facebook.ClientID,
			cfg.OAuth.Facebook.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderFacebook, cfg.OAuth.Facebook.Scope),
		)
	}

	if cfg.OAuth.WindowsLive.Enabled {
		providersMap["windowslive"] = providers.NewWindowsliveProvider(
			cfg.OAuth.WindowsLive.ClientID,
			cfg.OAuth.WindowsLive.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderWindowslive, cfg.OAuth.WindowsLive.Scope),
		)
	}

	if cfg.OAuth.Strava.Enabled {
		providersMap["strava"] = providers.NewStravaProvider(
			cfg.OAuth.Strava.ClientID,
			cfg.OAuth.Strava.ClientSecret,
			cfg.ServerURL,
			getScopes(api.SignInProviderStrava, cfg.OAuth.Strava.Scope),
		)
	}

	if cfg.OAuth.Twitter.Enabled {
		providersMap["twitter"] = providers.NewTwitterProvider(
			cfg.OAuth.Twitter.ConsumerKey,
			cfg.OAuth.Twitter.ConsumerSecret,
			cfg.ServerURL,
		)
	}

	return providersMap, nil
}
