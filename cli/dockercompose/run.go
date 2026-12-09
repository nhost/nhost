package dockercompose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nhost/be/services/mimir/model"
)

func runVolumeName(
	runName string,
	volumeName string,
	branchName string,
) string {
	return fmt.Sprintf("%s-run-%s-%s", sanitizeBranch(branchName), runName, volumeName)
}

func run(
	cfg *model.ConfigRunServiceConfig,
	branchName string,
	healthCheckCommand []string,
) *Service {
	env := map[string]string{}
	for _, e := range cfg.GetEnvironment() {
		env[e.GetName()] = e.GetValue()
	}

	ports := make([]Port, 0, len(cfg.GetPorts()))
	for _, p := range cfg.GetPorts() {
		if deptr(p.GetPublish()) {
			proto := "tcp"
			if p.GetType() == "udp" {
				proto = p.GetType()
			}

			ports = append(ports, Port{
				Mode:      "ingress",
				Target:    uint(p.GetPort()),
				Published: strconv.FormatUint(uint64(p.GetPort()), 10),
				Protocol:  proto,
			})
		}
	}

	volumes := make([]Volume, 0, len(cfg.GetResources().GetStorage()))
	for _, s := range cfg.GetResources().GetStorage() {
		volumes = append(volumes, Volume{
			Type:     "volume",
			Source:   runVolumeName(cfg.GetName(), s.GetName(), branchName),
			Target:   s.GetPath(),
			ReadOnly: new(false),
		})
	}

	// Nhost Cloud passes the Run command as container args, keeping the image entrypoint.
	return &Service{
		Image:       cfg.GetImage().GetImage(),
		DependsOn:   map[string]DependsOn{},
		EntryPoint:  nil,
		Command:     escapeComposeArgs(cfg.GetCommand()),
		Environment: env,
		ExtraHosts:  extraHosts,
		HealthCheck: runHealthCheck(healthCheckCommand),
		Labels:      map[string]string{},
		Networks:    nil,
		Ports:       ports,
		Restart:     "always",
		User:        nil,
		Volumes:     volumes,
		WorkingDir:  nil,
	}
}

// escapeComposeArgs prevents Compose from substituting host variables in Run args.
func escapeComposeArgs(args []string) []string {
	escaped := slices.Clone(args)
	for i, arg := range escaped {
		escaped[i] = strings.ReplaceAll(arg, "$", "$$")
	}

	return escaped
}

func runHealthCheck(command []string) *HealthCheck {
	if len(command) == 0 {
		return nil
	}

	test := make([]string, 1, len(command)+1)
	test[0] = "CMD"

	// Pass arguments through Compose without substituting host variables.
	for _, arg := range command {
		test = append(test, strings.ReplaceAll(arg, "$", "$$"))
	}

	return &HealthCheck{
		Test:        test,
		Timeout:     "5s",
		Interval:    "2s",
		StartPeriod: "30s",
	}
}
