package dockerclient_test

import (
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/installer/dockerclient"
	"github.com/sntns/nemo/next/pkg/target"
)

// gill is given the address of a Docker as an installer is: its variables and
// its files. The manifest may have a CA and no certificate of a client.
func TestConnectWithTLS(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Api-Version", "1.50")
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	serverCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	host := "tcp://" + server.Listener.Addr().String()

	testCases := map[string]struct {
		endpoint target.Endpoint
		connects bool
	}{
		"its CA": {
			endpoint: target.Endpoint{Host: host, CA: serverCA},
			connects: true,
		},
		"another CA": {
			endpoint: target.Endpoint{Host: host, CA: []byte("none")},
			connects: false,
		},
		"a context that skips checks": {
			endpoint: target.Endpoint{Host: host, CA: serverCA, SkipTLSVerify: true},
			connects: true,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			access := target.NewDockerAccess(testCase.endpoint)
			certificateFolder := t.TempDir()
			for filePath, content := range access.Files {
				if err := os.WriteFile(filepath.Join(certificateFolder, path.Base(filePath)), content, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("DOCKER_HOST", access.Environment["DOCKER_HOST"])
			t.Setenv("DOCKER_TLS_VERIFY", access.Environment["DOCKER_TLS_VERIFY"])
			t.Setenv("DOCKER_CERT_PATH", certificateFolder)

			dockerClient, err := dockerclient.ConnectToTarget(t.Context())
			if (err == nil) != testCase.connects {
				t.Fatalf("expected to connect: %t, got the error %v", testCase.connects, err)
			}
			if err == nil {
				_ = dockerClient.Close()
			}
		})
	}
}
