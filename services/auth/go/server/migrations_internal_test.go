package server

import "testing"

func TestMigrationsURL(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		cfg  PostgresConfig
		want string
	}{
		{"falls back to pool URL", PostgresConfig{URL: "postgres://pool", MigrationsURL: ""}, "postgres://pool"},
		{"uses explicit URL", PostgresConfig{URL: "postgres://pool", MigrationsURL: "postgres://migrations"}, "postgres://migrations"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := migrationsURL(tt.cfg); got != tt.want {
				t.Errorf("migration URL = %q; want %q", got, tt.want)
			}
		})
	}
}
