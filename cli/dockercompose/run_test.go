package dockercompose //nolint:testpackage

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/be/services/mimir/model"
	"gopkg.in/yaml.v3"
)

func TestRun(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		cfg      func() *model.ConfigRunServiceConfig
		useTlS   bool
		expected func() *Service
	}{
		{
			name: "success",
			cfg: func() *model.ConfigRunServiceConfig {
				return &model.ConfigRunServiceConfig{
					Name: "service-name",
					Image: &model.ConfigRunServiceImage{
						Image:           "image:tag",
						PullCredentials: nil,
					},
					Command: []string{"asd", "$QWE"},
					Environment: []*model.ConfigEnvironmentVariable{
						{
							Name:  "ENV",
							Value: "value",
						},
						{
							Name:  "ENV2",
							Value: "value2",
						},
					},
					Ports: []*model.ConfigRunServicePort{
						{
							Port:    80,
							Type:    "http",
							Publish: new(true),
							Ingresses: []*model.ConfigIngress{
								{
									Fqdn: []string{"svc.domain.com"},
								},
							},
						},
						{
							Port:      3000,
							Type:      "tcp",
							Publish:   new(false),
							Ingresses: nil,
						},
						{
							Port:      3000,
							Type:      "udp",
							Publish:   new(false),
							Ingresses: nil,
						},
					},
					Resources: &model.ConfigRunServiceResources{
						Compute: &model.ConfigComputeResources{
							Cpu:    250,
							Memory: 512,
						},
						Storage: []*model.ConfigRunServiceResourcesStorage{
							{
								Name:     "asd",
								Capacity: 1,
								Path:     "/path/to/asd",
							},
						},
						Replicas:   1,
						Autoscaler: nil,
					},
					HealthCheck: &model.ConfigHealthCheck{
						Port:                80,
						InitialDelaySeconds: new(10),
						ProbePeriodSeconds:  new(10),
					},
				}
			},
			useTlS: false,
			expected: func() *Service {
				return &Service{
					Image:       "image:tag",
					DependsOn:   map[string]DependsOn{},
					EntryPoint:  nil,
					Command:     []string{"asd", "$$QWE"},
					Environment: map[string]string{"ENV": "value", "ENV2": "value2"},
					ExtraHosts: []string{
						"host.docker.internal:host-gateway",
					},
					Labels:   map[string]string{},
					Networks: nil,
					Ports: []Port{
						{Mode: "ingress", Target: 80, Published: "80", Protocol: "tcp"},
					},
					Restart:     "always",
					WorkingDir:  nil,
					HealthCheck: nil,
					Volumes: []Volume{
						{
							Type:     "volume",
							Source:   "branch-run-service-name-asd",
							Target:   "/path/to/asd",
							ReadOnly: new(false),
						},
					},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := run(tc.cfg(), "branch", nil)
			if diff := cmp.Diff(tc.expected(), got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestRunCommandYAML(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "configured args",
			args: []string{"serve", "--label=two words"},
			want: []string{"serve", "--label=two words"},
		},
		{
			name: "dollar signs stay literal",
			args: []string{"sh", "-c", "echo $PORT $$"},
			want: []string{"sh", "-c", "echo $$PORT $$$$"},
		},
		{name: "empty", args: []string{}, want: nil},
		{name: "omitted", args: nil, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := yaml.Marshal(
				run(&model.ConfigRunServiceConfig{Command: tt.args}, "branch", nil),
			)
			if err != nil {
				t.Fatal(err)
			}

			var fields map[string]yaml.Node
			if err := yaml.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}

			if _, ok := fields["entrypoint"]; ok {
				t.Fatal("Run services must inherit the image entrypoint")
			}

			node, ok := fields["command"]
			if ok != (len(tt.want) > 0) {
				t.Fatalf("Compose command present = %t with args %q", ok, tt.args)
			}

			if !ok {
				return
			}

			var got []string
			if err := node.Decode(&got); err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestRunHealthCheck(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		command []string
		want    []string
	}{
		{"exec command", []string{"ai", "healthcheck"}, []string{"CMD", "ai", "healthcheck"}},
		{
			"shell variable",
			[]string{"sh", "-c", "echo $PORT"},
			[]string{"CMD", "sh", "-c", "echo $$PORT"},
		},
		{"shell pid", []string{"sh", "-c", "echo $$"}, []string{"CMD", "sh", "-c", "echo $$$$"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := run(&model.ConfigRunServiceConfig{}, "branch", tt.command)

			want := &HealthCheck{
				Test:        tt.want,
				Timeout:     "5s",
				Interval:    "2s",
				StartPeriod: "30s",
			}
			if diff := cmp.Diff(want, got.HealthCheck); diff != "" {
				t.Error(diff)
			}
		})
	}
}
