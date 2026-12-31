package server_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func commandDeps(t *testing.T, pkg string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-f", `{{range .Deps}}{{.}}{{"\n"}}{{end}}`, pkg)
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list %s: %v\n%s", pkg, err, out)
	}
	var deps []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			deps = append(deps, line)
		}
	}
	return deps
}

func TestCommandDependenciesStaySeparated(t *testing.T) {
	const mod = "github.com/safari3308/audiobook/"
	cases := []struct {
		name      string
		cmd       string
		forbidden []string
	}{
		{
			name: "hosting has no studio packages",
			cmd:  "./cmd/audiobook-hosting",
			forbidden: []string{
				"internal/importer",
				"internal/narrate",
				"internal/tts",
				"internal/setup",
				"internal/backup",
				"internal/export",
				"internal/publish",
				"internal/server/studio",
				"internal/config/studio",
				"internal/studiodb",
			},
		},
		{
			name: "studio has no hosting packages",
			cmd:  "./cmd/audiobook",
			forbidden: []string{
				"internal/audiomove",
				"internal/pairing",
				"internal/progress",
				"internal/bookmark",
				"internal/dictionary",
				"internal/server/hosting",
				"internal/config/hosting",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := commandDeps(t, tc.cmd)
			for _, dep := range deps {
				for _, bad := range tc.forbidden {
					full := mod + bad
					if dep == full || strings.HasPrefix(dep, full+"/") {
						t.Errorf("%s must not depend on %s (found %s)", tc.cmd, full, dep)
					}
				}
			}
		})
	}
}
