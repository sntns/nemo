package cnab_test

import "testing"

func TestCheckOverride(t *testing.T) {
	const imageError = "override: services.proxy.image: an override cannot change the images of the bundle"
	const buildError = "override: services.proxy.build: an override cannot change the images of the bundle"
	const serviceError = "override: services.sidecar is not a service of the bundle: an override cannot add a service"

	tests := []struct {
		name          string
		override      string
		expectedError string
	}{
		{
			name:     "empty",
			override: " \n",
		},
		{
			name: "settings of a service, and a volume",
			override: `
services:
  proxy:
    environment: { LOG_LEVEL: debug }
    ports: ["443:443"]
volumes:
  acme: {}
`,
		},
		{
			name: "image and new service",
			override: `
services:
  proxy:
    image: traefik:4
  sidecar:
    image: busybox
`,
			expectedError: imageError + "\n" + serviceError,
		},
		{
			name:          "build",
			override:      "services: { proxy: { build: . } }",
			expectedError: buildError,
		},
		{
			name:          "image removed",
			override:      "services: { proxy: { image: !reset null } }",
			expectedError: imageError,
		},
		{
			name: "image of an alias",
			override: `
x-other: &other { image: traefik:4 }
services: { proxy: *other }
`,
			expectedError: imageError,
		},
		{
			name: "image of a merge key",
			override: `
x-other: &other { image: traefik:4 }
services: { proxy: { <<: *other, restart: always } }
`,
			expectedError: imageError,
		},
		{
			name: "image of one of several merge keys",
			override: `
x-labels: &labels { labels: { team: web } }
x-other: &other { image: traefik:4 }
services: { proxy: { <<: [*labels, *other] } }
`,
			expectedError: imageError,
		},
		{
			name:          "alias that contains itself",
			override:      "services: &services { proxy: *services }",
			expectedError: "override: yaml: anchor 'services' value contains itself",
		},
		{
			name:          "list",
			override:      "- proxy",
			expectedError: "override: not a compose document: expected a mapping with keys such as services, secrets or configs",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := newProxyCompose().CheckOverride(tc.override)
			errorText := ""
			if err != nil {
				errorText = err.Error()
			}
			if errorText != tc.expectedError {
				t.Errorf("expected the error %q, got %q", tc.expectedError, errorText)
			}
		})
	}
}
