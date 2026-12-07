package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/nhost/nhost/services/auth/go/controller"
)

func getJWTGetter(cfg *Config, db controller.DBClient) (*controller.JWTGetter, error) {
	var (
		rawClaims map[string]string
		defaults  map[string]any
	)

	if cfg.JWT.CustomClaims != "" {
		if err := json.Unmarshal([]byte(cfg.JWT.CustomClaims), &rawClaims); err != nil {
			return nil, fmt.Errorf("failed to unmarshal custom claims: %w", err)
		}
	}

	if cfg.JWT.CustomClaimsDefaults != "" {
		if err := json.Unmarshal(
			[]byte(cfg.JWT.CustomClaimsDefaults),
			&defaults,
		); err != nil {
			return nil, fmt.Errorf("failed to unmarshal custom claims defaults: %w", err)
		}
	}

	var (
		customClaimer controller.CustomClaimer
		err           error
	)

	if len(rawClaims) > 0 {
		customClaimer, err = controller.NewCustomClaims(
			rawClaims,
			&http.Client{}, //nolint:exhaustruct
			cfg.Hasura.GraphQLURL,
			defaults,
			controller.CustomClaimerAddAdminSecret(cfg.Hasura.AdminSecret),
		)
		if err != nil {
			return nil, fmt.Errorf("error creating custom claimer: %w", err)
		}
	}

	jwtGetter, err := controller.NewJWTGetter(
		[]byte(cfg.Hasura.JWTSecret),
		time.Duration(cfg.JWT.AccessTokenExpiresIn)*time.Second,
		customClaimer,
		controller.ElevationConfig{
			Mode:            cfg.JWT.RequireElevatedClaim,
			TOTPEnabled:     cfg.TOTP.Enabled,
			WebauthnEnabled: cfg.WebAuthn.Enabled,
			OTPEmailEnabled: cfg.OTP.EmailEnabled,
			OTPSmsEnabled:   cfg.OTP.SMSEnabled,
		},
		db,
		cfg.ServerURL,
		cfg.JWT.Audience,
	)
	if err != nil {
		return nil, fmt.Errorf("error creating jwt getter: %w", err)
	}

	return jwtGetter, nil
}
