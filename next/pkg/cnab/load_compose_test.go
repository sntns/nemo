package cnab_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/sirupsen/logrus"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestComposeLoad(t *testing.T) {
	compose := newProxyCompose()
	documentsBefore, err := json.Marshal(compose.Documents)
	if err != nil {
		t.Fatal(err)
	}

	project, err := compose.Load(t.Context(), "shop", "/", types.Mapping{"PROXY_VERSION": "3.1"}, "", true)
	if err != nil {
		t.Fatal(err)
	}

	if project.Name != "shop" {
		t.Errorf("expected the project shop, got %s", project.Name)
	}
	proxy := project.Services["proxy"]
	if proxy.Image != "traefik:3.1" {
		t.Errorf("expected the image traefik:3.1, got %s", proxy.Image)
	}
	if len(proxy.Ports) != 1 || proxy.Ports[0].Published != "8080" {
		t.Errorf("expected the port 8080, got %+v", proxy.Ports)
	}
	// The loader changes what it is given: the ports become objects.
	documentsAfter, err := json.Marshal(compose.Documents)
	if err != nil {
		t.Fatal(err)
	}
	if string(documentsAfter) != string(documentsBefore) {
		t.Errorf("expected the documents of the bundle unchanged:\n%s\ngot\n%s", documentsBefore, documentsAfter)
	}
}

// The numbers of a bundle.json are float64. The loader refuses them, or panics.
func TestComposeLoadNumbers(t *testing.T) {
	compose := newCompose(map[string]any{
		"services": map[string]any{
			"web": map[string]any{
				"image": "nginx",
				"ulimits": map[string]any{
					"nofile": map[string]any{"soft": 1024.0, "hard": 2048.0},
					"nproc":  512.0,
				},
				"ports": []any{
					map[string]any{"target": 80.0, "published": 8080.0},
				},
				"configs": []any{
					map[string]any{"source": "app", "mode": 288.0},
				},
				"deploy": map[string]any{
					"update_config": map[string]any{"max_failure_ratio": 0.5},
				},
			},
		},
		"configs": map[string]any{
			"app": map[string]any{"content": "hello"},
		},
	})

	project, err := compose.Load(t.Context(), "shop", "/", types.Mapping{}, "", true)
	if err != nil {
		t.Fatal(err)
	}

	web := project.Services["web"]
	if web.Ulimits["nofile"].Soft != 1024 {
		t.Errorf("nofile: expected the soft limit 1024, got %d", web.Ulimits["nofile"].Soft)
	}
	if web.Ulimits["nofile"].Hard != 2048 {
		t.Errorf("nofile: expected the hard limit 2048, got %d", web.Ulimits["nofile"].Hard)
	}
	if web.Ulimits["nproc"].Single != 512 {
		t.Errorf("nproc: expected the limit 512, got %d", web.Ulimits["nproc"].Single)
	}
	if web.Ports[0].Published != "8080" {
		t.Errorf("expected the published port 8080, got %s", web.Ports[0].Published)
	}
	if web.Ports[0].Target != 80 {
		t.Errorf("expected the target port 80, got %d", web.Ports[0].Target)
	}
	if web.Configs[0].Mode == nil {
		t.Fatal("expected the config to have a mode, got none")
	}
	if *web.Configs[0].Mode != 0o440 {
		t.Errorf("expected the mode 0440, got %v", web.Configs[0].Mode)
	}
	if web.Deploy.UpdateConfig.MaxFailureRatio != 0.5 {
		t.Errorf("expected the ratio 0.5, got %v", web.Deploy.UpdateConfig.MaxFailureRatio)
	}
}

func TestComposeLoadFiles(t *testing.T) {
	folder := t.TempDir()
	environmentPath := filepath.Join(folder, "secret.env")
	if err := os.WriteFile(environmentPath, []byte("TOKEN=s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	labelsPath := filepath.Join(folder, "labels")
	if err := os.WriteFile(labelsPath, []byte("team=shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(folder, "other.yaml")
	if err := os.WriteFile(composePath, []byte("services: {base: {image: busybox}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		readsFiles bool
	}{
		{name: "on the machine of the installer", readsFiles: true},
		{name: "on another machine", readsFiles: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("env_file and label_file", func(t *testing.T) {
				compose := newCompose(map[string]any{
					"services": map[string]any{
						"web": map[string]any{
							"image":      "nginx",
							"env_file":   []any{environmentPath},
							"label_file": []any{labelsPath},
						},
					},
				})
				project, err := compose.Load(t.Context(), "shop", "/", types.Mapping{}, "", tc.readsFiles)
				if err != nil {
					t.Fatal(err)
				}

				_, hasToken := project.Services["web"].Environment["TOKEN"]
				if hasToken != tc.readsFiles {
					t.Errorf("env_file is read: expected %v, got %v", tc.readsFiles, hasToken)
				}
				_, hasTeam := project.Services["web"].Labels["team"]
				if hasTeam != tc.readsFiles {
					t.Errorf("label_file is read: expected %v, got %v", tc.readsFiles, hasTeam)
				}
			})

			t.Run("include", func(t *testing.T) {
				compose := newCompose(map[string]any{
					"include":  []any{composePath},
					"services": map[string]any{"web": map[string]any{"image": "nginx"}},
				})
				project, err := compose.Load(t.Context(), "shop", "/", types.Mapping{}, "", tc.readsFiles)
				if err != nil {
					t.Fatal(err)
				}

				_, hasBase := project.Services["base"]
				if hasBase != tc.readsFiles {
					t.Errorf("include is read: expected %v, got %v", tc.readsFiles, hasBase)
				}
			})

			t.Run("extends", func(t *testing.T) {
				compose := newCompose(map[string]any{
					"services": map[string]any{
						"web": map[string]any{
							"extends": map[string]any{"file": composePath, "service": "base"},
						},
					},
				})
				project, err := compose.Load(t.Context(), "shop", "/", types.Mapping{}, "", tc.readsFiles)
				if !tc.readsFiles {
					checkErrorContains(t, err, "the file "+composePath+" cannot be read, because a bundle does not contain files")
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if project.Services["web"].Image != "busybox" {
					t.Errorf("expected the image busybox, got %s", project.Services["web"].Image)
				}
			})
		})
	}
}

func TestComposeLoadOverride(t *testing.T) {
	t.Run("merged", func(t *testing.T) {
		project, err := newProxyCompose().Load(t.Context(), "shop", "/", types.Mapping{}, `
services:
  proxy:
    command: ["--ping"]
    environment:
      LOG_LEVEL: debug
      ACME_PROVIDER: ovh
    secrets: !override [acme-secret]
secrets:
  acme-secret: { environment: ACME_SECRET }
`, true)
		if err != nil {
			t.Fatal(err)
		}

		proxy := project.Services["proxy"]
		if proxy.Image != "traefik:3" {
			t.Errorf("expected the image of the bundle, traefik:3, got %s", proxy.Image)
		}
		// A command is replaced as a whole, and an environment key by key.
		if !slices.Equal(proxy.Command, []string{"--ping"}) {
			t.Errorf("expected the command --ping, got %v", proxy.Command)
		}
		environment := proxy.Environment.ToMapping()
		if environment["LOG_LEVEL"] != "debug" {
			t.Errorf("expected LOG_LEVEL=debug, got %s", environment["LOG_LEVEL"])
		}
		if environment["TZ"] != "UTC" {
			t.Errorf("expected TZ=UTC, got %s", environment["TZ"])
		}
		if environment["ACME_PROVIDER"] != "ovh" {
			t.Errorf("expected ACME_PROVIDER=ovh, got %s", environment["ACME_PROVIDER"])
		}
		if len(proxy.Secrets) != 1 || proxy.Secrets[0].Source != "acme-secret" {
			t.Errorf("expected the secret acme-secret alone, got %+v", proxy.Secrets)
		}
		_, hasSecret := project.Secrets["acme-secret"]
		if !hasSecret {
			t.Errorf("expected the project to have acme-secret, got %+v", project.Secrets)
		}
	})

	t.Run("list removed", func(t *testing.T) {
		project, err := newProxyCompose().Load(t.Context(), "shop", "/", types.Mapping{}, "services: { proxy: { secrets: !reset [] } }", true)
		if err != nil {
			t.Fatal(err)
		}
		if len(project.Services["proxy"].Secrets) != 0 {
			t.Errorf("expected no secret, got %+v", project.Services["proxy"].Secrets)
		}
	})
}

func newCompose(config map[string]any) cnab.Compose {
	return cnab.Compose{
		SchemaVersion: cnab.ComposeSchemaVersion,
		Documents: []cnab.ComposeDocument{
			{
				Name:   "compose.yaml",
				Config: config,
			},
		},
	}
}

// newProxyCompose returns the compose document of a proxy, with a secret.
func newProxyCompose() cnab.Compose {
	return newCompose(map[string]any{
		"services": map[string]any{
			"proxy": map[string]any{
				"image":       "traefik:${PROXY_VERSION:-3}",
				"command":     []any{"--ping", "--api"},
				"environment": map[string]any{"LOG_LEVEL": "info", "TZ": "UTC"},
				"ports":       []any{"8080:80"},
				"secrets":     []any{"certificate"},
			},
		},
		"secrets": map[string]any{
			"certificate": map[string]any{"environment": "CERTIFICATE"},
		},
	})
}

// Only the installer warns of a variable that has no value: nemo loads the same documents
// to plan, and its output is not a log.
func TestLoadComposeVariableWarning(t *testing.T) {
	for _, readsFiles := range []bool{true, false} {
		t.Run(fmt.Sprintf("reads files %t", readsFiles), func(t *testing.T) {
			var printedText bytes.Buffer
			previousOutput := logrus.StandardLogger().Out
			logrus.SetOutput(&printedText)
			t.Cleanup(func() { logrus.SetOutput(previousOutput) })
			compose := cnab.Compose{
				Documents: []cnab.ComposeDocument{
					{Config: map[string]any{"services": map[string]any{"web": map[string]any{"image": "nginx:${TAG}"}}}},
				},
			}

			_, err := compose.Load(t.Context(), "shop", "/cnab/app", nil, "", readsFiles)
			if err != nil {
				t.Fatal(err)
			}

			if hasWarning := strings.Contains(printedText.String(), "TAG"); hasWarning != readsFiles {
				t.Errorf("expected a warning: %t, got %q", readsFiles, printedText.String())
			}
		})
	}
}
