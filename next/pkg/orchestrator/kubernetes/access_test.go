package kubernetes_test

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator/kubernetes"
)

const manifestYAML = `schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  kubernetes:
    kubeconfig: {path: ./kubeconfig}
    context: prod
installations: [{name: web, bundle: {repository: ghcr.io/example/web, version: 1.0.0}}]
`

// An installer gets the context that the manifest names, and no other.
func TestGetAccessWithContext(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "kubeconfig"), []byte(kubeconfigYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	stackManifest, err := manifest.Decode([]byte(manifestYAML), folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := stackManifest.Validate(); err != nil {
		t.Fatal(err)
	}
	openedOrchestrator, err := kubernetes.Open(newPluginConfig(string(stackManifest.Target.Settings["kubernetes"])))
	if err != nil {
		t.Fatal(err)
	}

	access, err := openedOrchestrator.GetAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if access.Environment["KUBECONFIG"] != kubernetes.KubeconfigPath {
		t.Errorf("expected KUBECONFIG to be %s, got %v", kubernetes.KubeconfigPath, access.Environment)
	}
	kubeconfig := string(access.Files[kubernetes.KubeconfigPath])
	if !strings.Contains(kubeconfig, "prod.example.com") {
		t.Errorf("expected the kubeconfig to have the cluster of prod, got\n%s", kubeconfig)
	}
	if strings.Contains(kubeconfig, "staging.example.com") {
		t.Errorf("expected the kubeconfig not to have the cluster of staging, got\n%s", kubeconfig)
	}
	if len(access.Secrets) == 0 || string(access.Secrets[0]) != "t0ken" {
		t.Errorf("expected the token to be a secret, got %q", access.Secrets)
	}
}

// An installer does not have the programs of this machine.
func TestGetAccessWithCredentialProgram(t *testing.T) {
	kubeconfig := strings.Replace(kubeconfigYAML, "current-context: staging", "current-context: eks", 1)
	_, err := openWithKubeconfig(t, kubeconfig).GetAccess(t.Context())
	if !errors.Is(err, errdefs.ErrUnsupported) {
		t.Errorf("expected a user whose credentials come from a program to be refused, got %v", err)
	}
}

// What a kubeconfig proves its user with is secret, as it is written there and decoded.
func TestGetAccessSecrets(t *testing.T) {
	const privateKey = "-----BEGIN PRIVATE KEY-----"
	encodedKey := base64.StdEncoding.EncodeToString([]byte(privateKey))
	encodedCertificate := base64.StdEncoding.EncodeToString([]byte("a certificate"))
	userYAML := "{username: ci, password: s3cret, client-key-data: " + encodedKey + ", client-certificate-data: " + encodedCertificate + "}"
	kubeconfig := strings.Replace(kubeconfigYAML, "{token: t0ken}", userYAML, 1)

	access, err := openWithKubeconfig(t, kubeconfig).GetAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var secrets []string
	for _, secret := range access.Secrets {
		if len(secret) > 0 {
			secrets = append(secrets, string(secret))
		}
	}
	expectedSecrets := []string{"s3cret", privateKey, encodedKey}
	if !slices.Equal(secrets, expectedSecrets) {
		t.Errorf("expected the secrets %q, got %q", expectedSecrets, secrets)
	}
	givenKubeconfig := string(access.Files[kubernetes.KubeconfigPath])
	if !strings.Contains(givenKubeconfig, encodedKey) {
		t.Errorf("expected the kubeconfig to have the key, got\n%s", givenKubeconfig)
	}
}

// An installer does not have the files of this machine: what the kubeconfig names is read
// into it.
func TestGetAccessReadsFiles(t *testing.T) {
	authorityFile := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(authorityFile, []byte("the staging CA"), 0o600); err != nil {
		t.Fatal(err)
	}
	kubeconfig := strings.Replace(kubeconfigYAML, `server: "https://staging`, `certificate-authority: '`+authorityFile+`', server: "https://staging`, 1)

	access, err := openWithKubeconfig(t, kubeconfig).GetAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	givenKubeconfig := string(access.Files[kubernetes.KubeconfigPath])
	if strings.Contains(givenKubeconfig, authorityFile) {
		t.Errorf("expected the kubeconfig not to name %s, got\n%s", authorityFile, givenKubeconfig)
	}
	encodedAuthority := base64.StdEncoding.EncodeToString([]byte("the staging CA"))
	if !strings.Contains(givenKubeconfig, encodedAuthority) {
		t.Errorf("expected the kubeconfig to have the authority, got\n%s", givenKubeconfig)
	}
}

// kubectl reads the token in a file: the installer gets the token, not the file.
func TestGetAccessWithTokenFile(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	tests := []struct {
		name string
		// fileContent is nil if the file does not exist.
		fileContent   []byte
		user          string
		expectedError string
	}{
		{
			name:        "a token in a file",
			fileContent: []byte("file-t0ken\n"),
			user:        "{tokenFile: " + tokenFile + "}",
		},
		{
			// kubectl takes the token of the file too.
			name:        "a token and a file",
			fileContent: []byte("file-t0ken"),
			user:        "{token: old-t0ken, tokenFile: " + tokenFile + "}",
		},
		{
			name:          "a file that does not exist",
			user:          "{tokenFile: " + tokenFile + "}",
			expectedError: "target.kubernetes: cannot read the tokenFile of user ci in the kubeconfig: open " + tokenFile + ": " + syscall.ENOENT.Error(),
		},
		{
			name:          "an empty file",
			fileContent:   []byte("\n"),
			user:          "{tokenFile: " + tokenFile + "}",
			expectedError: "target.kubernetes: the tokenFile of user ci in the kubeconfig is empty: " + tokenFile,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(tokenFile)
			if tc.fileContent != nil {
				if err := os.WriteFile(tokenFile, tc.fileContent, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kubeconfig := strings.Replace(kubeconfigYAML, "{token: t0ken}", tc.user, 1)

			access, err := openWithKubeconfig(t, kubeconfig).GetAccess(t.Context())
			if tc.expectedError != "" {
				if err == nil || err.Error() != tc.expectedError {
					t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			givenKubeconfig := string(access.Files[kubernetes.KubeconfigPath])
			if !strings.Contains(givenKubeconfig, "token: file-t0ken\n") {
				t.Errorf("expected the kubeconfig to have the token, got\n%s", givenKubeconfig)
			}
			if strings.Contains(givenKubeconfig, "tokenFile") {
				t.Errorf("expected the kubeconfig not to name the file, got\n%s", givenKubeconfig)
			}
			hasSecret := slices.ContainsFunc(access.Secrets, func(secret []byte) bool { return string(secret) == "file-t0ken" })
			if !hasSecret {
				t.Errorf("expected the token to be a secret, got %q", access.Secrets)
			}
		})
	}
}
