package dockercompose

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/be/services/mimir/schema/appconfig"
)

func ai(
	cfg *model.ConfigConfig,
) *Service {
	envars := appconfig.AIEnv(
		cfg,
		"http://graphql:8080/v1/graphql",
		"postgres://postgres@postgres:5432/local?sslmode=disable",
		"http://storage:5000/v1",
		"",
	)

	return aiService("nhost/graphite:"+*cfg.GetAi().GetVersion(), "graphite", envars)
}

func aiService(image, binary string, envars []appconfig.EnvVar) *Service {
	env := make(map[string]string, len(envars))
	for _, v := range envars {
		env[v.Name] = v.Value
	}

	return &Service{
		Image: image,
		DependsOn: map[string]DependsOn{
			"graphql": {
				Condition: "service_healthy",
			},
			"postgres": {
				Condition: "service_healthy",
			},
			"auth": {
				Condition: "service_healthy",
			},
		},
		EntryPoint: nil,
		Command: []string{
			"serve",
		},
		Environment: env,
		ExtraHosts:  extraHosts,
		Labels:      nil,
		Networks:    nil,
		Ports:       nil,
		Restart:     "always",
		User:        nil,
		HealthCheck: &HealthCheck{
			Test: []string{
				"CMD", binary, "healthcheck",
			},
			Timeout:     "60s",
			Interval:    "5s",
			StartPeriod: "10s",
		},
		Volumes:    nil,
		WorkingDir: nil,
	}
}

const (
	DefaultAIPort      = 8090
	nhostAIImagePrefix = "nhost/ai:"
	maxAIPort          = 65535
)

var (
	errAIImageVersion = errors.New("missing Nhost AI image version")
	errAIPort         = errors.New("port for Nhost AI must be between 0 and 65535")
	errAIRequiresAuth = errors.New("local Auth is required for Nhost AI")
)

func nhostAI(cfg *model.ConfigConfig, port uint) (*Service, error) {
	version := cfg.GetAi().GetNhost().GetVersion()
	if version == nil || *version == "" {
		return nil, errAIImageVersion
	}

	if port > maxAIPort {
		return nil, errAIPort
	}

	envVars, err := appconfig.NhostAIEnv(
		cfg,
		"http://graphql:8080/v1/graphql",
		"postgres://postgres@postgres:5432/local?sslmode=disable",
	)
	if err != nil {
		return nil, fmt.Errorf("building Nhost AI environment: %w", err)
	}

	service := aiService(nhostAIImagePrefix+*version, "ai", envVars)

	if port > 0 {
		service.Ports = []Port{{
			Mode: "host", Target: DefaultAIPort, HostIP: "127.0.0.1",
			Published: strconv.FormatUint(uint64(port), 10), Protocol: "tcp",
		}}
	}

	return service, nil
}

func (s *Service) IsNhostAI() bool {
	return s != nil && strings.HasPrefix(s.Image, nhostAIImagePrefix)
}
