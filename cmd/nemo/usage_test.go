package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestUnknownCommandsAndFlags(t *testing.T) {
	env := newTestEnv(t)
	tests := []struct {
		args          []string
		expectedError string
	}{
		{
			args:          []string{"bundle", "cpoy", "oci:a", "docker://b"},
			expectedError: "unknown command \"cpoy\" for \"nemo bundle\"\n\nDid you mean this?\n\tcopy\n",
		},
		{
			args:          []string{"bundle", "push", "-f", "C", "-o", "oci:a"},
			expectedError: `unknown command "push" for "nemo bundle"`,
		},
		{
			args:          []string{"bundle", "build", "-f", "C", "--push"},
			expectedError: "unknown flag: --push",
		},
		{
			args:          []string{"installation", "show"},
			expectedError: `unknown command "show" for "nemo installation"`,
		},
		{
			args:          []string{"stack", "put", "shop"},
			expectedError: "unknown command \"put\" for \"nemo stack\"\n",
		},
		{
			args:          []string{"stack", "lst"},
			expectedError: "unknown command \"lst\" for \"nemo stack\"\n\nDid you mean this?\n\tls\n",
		},
		{
			args:          []string{"stauts", "-f", "shop.yaml"},
			expectedError: "unknown command \"stauts\" for \"nemo\"\n\nDid you mean this?\n\tstatus\n",
		},
		{
			args:          []string{"stack", "--bogus"},
			expectedError: "unknown flag: --bogus",
		},
		{
			args:          []string{"stack", "ls", "--bogus"},
			expectedError: "unknown flag: --bogus",
		},
		{
			args:          []string{"up", "-f", "shop.yaml", "--parallel", "0"},
			expectedError: "invalid --parallel 0: must be at least 1",
		},
		{
			args:          []string{"down", "-f", "shop.yaml", "--parallel", "-1"},
			expectedError: "invalid --parallel -1: must be at least 1",
		},
	}
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			result := env.runCommand(tc.args...)
			assertFailed(t, tc.args, result, tc.expectedError)
			// A script must not read a help text as a result.
			if result.stdout != "" {
				t.Errorf("expected an empty stdout, got %s", result.stdout)
			}
		})
	}
}

func TestCommandGroupHelp(t *testing.T) {
	env := newTestEnv(t)
	for _, group := range []string{"bundle", "stack", "installation"} {
		t.Run(group, func(t *testing.T) {
			result := env.runCommand(group)
			assertSucceeded(t, []string{group}, result)
			assertContains(t, result.stdout, "Available Commands:")
		})
	}
}

func TestVersion(t *testing.T) {
	stdout := newTestEnv(t).mustRun("--version").stdout
	if expected := "nemo version " + nemoVersion + "\n"; stdout != expected {
		t.Errorf("expected %q, got %q", expected, stdout)
	}
}

func TestInvalidArguments(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", shopFile)
	t.Chdir(env.dir)

	tests := []struct {
		args          []string
		expectedError string
	}{
		{
			args:          []string{"stack", "import"},
			expectedError: "wrong number of arguments for \"nemo stack import\": expected FILE, see nemo stack import --help",
		},
		{
			args:          []string{"stack", "ls", "shop"},
			expectedError: "wrong number of arguments for \"nemo stack ls\": expected no argument, see nemo stack ls --help",
		},
		{
			args:          []string{"installation", "invoke", "web"},
			expectedError: "wrong number of arguments for \"nemo installation invoke\": expected INSTALLATION ACTION, see nemo installation invoke --help",
		},
		{
			args:          []string{"down", "--rmi", "local"},
			expectedError: "invalid --rmi local: must be all",
		},
		{
			args:          []string{"stack", "ls", "--format", "yaml"},
			expectedError: `"yaml" for "--format" flag: must be json`,
		},
		{
			args:          []string{"up", "--credential", "tls-key=s3cr3t"},
			expectedError: "invalid --credential tls-key: expected tls-key=env:VARIABLE, tls-key=path:FILE or tls-key=command:COMMAND",
		},
		{
			args:          []string{"installation", "install", "api", "-f", "oci:api.oci", "--stack", "shop"},
			expectedError: "-f takes the manifest of a stack, but oci:api.oci is a bundle: to install a bundle, run nemo installation install NAME --bundle oci:api.oci",
		},
		{
			args:          []string{"up", "-f", "build/bundle.json"},
			expectedError: "-f takes the manifest of a stack, but build/bundle.json is a bundle",
		},
		{
			args:          []string{"logs", "-f", "api"},
			expectedError: "open api: " + syscall.ENOENT.Error() + "\n  -f gives the manifest of the stack. To follow the logs, use --follow",
		},
		{
			args:          []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "blog"},
			expectedError: "stack blog not found: to create the stack, add --orchestrator with compose, swarm or kubernetes",
		},
	}
	for _, tc := range tests {
		t.Run(tc.expectedError, func(t *testing.T) {
			result := env.runCommand(tc.args...)
			assertFailed(t, tc.args, result, tc.expectedError)
			assertNotContains(t, result.stderr, "s3cr3t")
		})
	}
}

func TestBundleReference(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	// The same reference names a bundle for inspect and for install.
	const legacy = "vendor.example.com/legacy:2.3.0"
	assertContains(t, env.mustRun("bundle", "inspect", legacy).stdout, "legacy")
	env.mustRun("installation", "install", "legacy", "--bundle", legacy)
	assertContains(t, env.mustRun("stack", "inspect").stdout, "repository: vendor.example.com/legacy")
}

func TestFlagPathsRelativeToWorkingDirectory(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", shopFile)
	env.mustRun("up")
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "token"), []byte("t0ken"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workDir)
	install := []string{
		"installation", "install", "legacy",
		"--bundle", "docker://vendor.example.com/legacy:2.3.0",
		"--credential", "vendor-token=path:./token",
	}
	env.mustRun(append(install, "-f", shopFile)...)
	env.mustRun("installation", "uninstall", "legacy", "-f", shopFile, "--credential", "vendor-token=path:token")
	env.mustRun(install...)

	toolsFile := env.writeFile("tools.yaml", strings.Replace(shopYAML, "name: shop", "name: tools", 1))
	env.mustRun("stack", "import", toolsFile, "--remote", "oci:build/{{ .Component }}.oci")
	currentDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, env.mustRun("stack", "inspect", "tools").stdout, "remote: oci:"+filepath.Join(currentDir, "build")+string(filepath.Separator))

	// The paths were stored as absolute ones: another folder works too.
	t.Chdir(t.TempDir())
	env.mustRun("installation", "uninstall", "legacy", "--stack", "shop")
}

// The help of nemo says what the words of the other helps mean, and where its files are.
func TestHelpWords(t *testing.T) {
	env := newTestEnv(t)
	assertContains(t, env.mustRun("--help").stdout,
		"\n  bundle ",
		"\n  stack ",
		"\n  manifest ",
		"\n  installation ",
		"\n  records ",
		"NEMO_HOME (by\ndefault ~/.nemo)",
	)
	assertContains(t, env.mustRun("installation", "invoke", "--help").stdout, "with the value of the sensitive outputs")
}

// The manifest of the help is one that nemo accepts as it is written.
func TestUpHelpManifest(t *testing.T) {
	env := newTestEnv(t)
	help := env.mustRun("up", "--help").stdout
	_, manifestAndUsage, _ := strings.Cut(help, "such as this one:\n\n")
	helpManifest, _, isCut := strings.Cut(manifestAndUsage, "\n\nUsage:")
	if !isCut {
		t.Fatalf("expected a manifest in the help, got:\n%s", help)
	}
	helpFile := env.writeFile("help.yaml", strings.ReplaceAll("\n"+helpManifest, "\n  ", "\n"))
	env.mustRun("stack", "import", helpFile)
}

func TestInstallInNewKubernetesStack(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "kubernetes")
	assertContains(t, env.mustRun("stack", "inspect", "tools").stdout, "orchestrator: kubernetes")
}

func TestInstallInNewStackOptions(t *testing.T) {
	env := newTestEnv(t)
	t.Chdir(env.dir)
	kubeconfigFile := env.writeFile("kubeconfig", "apiVersion: v1\nkind: Config\n")
	install := []string{
		"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "kubernetes",
		"--driver", "kubernetes", "--kubeconfig", "kubeconfig", "--kube-context", "prod", "--namespace", "installers",
	}
	env.mustRun(install...)
	savedManifest := env.mustRun("stack", "inspect", "tools").stdout
	assertContains(t, savedManifest, "driver: kubernetes", "namespace: installers")
	// The cluster of the services and the one of the installers are the same.
	if strings.Count(savedManifest, "context: prod") != 2 || strings.Count(savedManifest, kubeconfigFile) != 2 {
		t.Errorf("expected the kubeconfig and the context twice, got:\n%s", savedManifest)
	}
	// The same command can run again, for example after a failure, and with fewer flags.
	env.mustRun(install...)
	installAgain := []string{"installation", "install", "addon", "--stack", "tools"}
	env.mustRun(append(installAgain, "--namespace", "installers", "--images", "registry")...)
	env.mustFail("stack tools already exists with other Kubernetes settings", append(installAgain, "--namespace", "other")...)
	env.mustFail("stack tools already exists with other Kubernetes settings", append(installAgain, "--kube-context", "staging")...)

	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "local", "--orchestrator", "compose", "--images", "registry")
	assertContains(t, env.mustRun("stack", "inspect", "local").stdout, "images: registry")

	installLocal := []string{"installation", "install", "addon", "--stack", "local"}
	env.mustFail("stack local already exists with another target.images: --images is only for a new stack", append(installLocal, "--images", "load")...)
	env.mustFail("stack local already exists with another installer.driver: --driver is only for a new stack", append(installLocal, "--driver", "kubernetes")...)

	remote := []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "remote", "--orchestrator", "kubernetes", "--kube-context", "prod", "--host", "ssh://ana@server"}
	env.mustRun(remote...)
	assertContains(t, env.mustRun("stack", "inspect", "remote").stdout, "host: ssh://ana@server")
	installRemote := []string{"installation", "install", "addon", "--stack", "remote"}
	env.mustFail("stack remote already exists with another host", append(installRemote, "--host", "ssh://ana@other")...)
	env.mustFail("stack remote already exists with another docker context", append(installRemote, "--context", "other")...)
	env.mustFail("stack remote already exists with other Kubernetes settings", append(installRemote, "--kube-context", "staging")...)
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "context", "--orchestrator", "compose", "--context", "server")
	assertContains(t, env.mustRun("stack", "inspect", "context").stdout, "context: server")

	installOther := []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "other", "--orchestrator", "compose"}
	env.mustFail("--kubeconfig is only for --orchestrator kubernetes or --driver kubernetes", append(installOther, "--kubeconfig", kubeconfigFile)...)
	env.mustFail("--kube-context is only for --orchestrator kubernetes or --driver kubernetes", append(installOther, "--kube-context", "prod")...)
	env.mustFail("--namespace is only for --driver kubernetes", append(installOther, "--namespace", "installers")...)
}

func TestHomeFlag(t *testing.T) {
	env := newTestEnv(t)
	otherHome := filepath.Join(env.dir, "other")
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML), "--home", otherHome)
	assertContains(t, env.mustRun("stack", "ls", "--home", otherHome).stdout, "shop")
	assertNotContains(t, env.mustRun("stack", "ls").stdout, "shop")
	if _, err := os.Stat(filepath.Join(otherHome, "shop", "manifest.yaml")); err != nil {
		t.Error(err)
	}
	env.mustFail("must not be empty", "stack", "ls", "--home", "")
	// The help does not have the folder of the person who reads it.
	assertNotContains(t, env.mustRun("--help").stdout, env.home)
}

func TestHelpGroups(t *testing.T) {
	env := newTestEnv(t)
	help := env.mustRun("--help").stdout
	assertContains(t, help,
		"\nCommon Commands:\n  up ",
		"\nManagement Commands:\n  stack ",
		"\nAdditional Commands:\n  help ",
	)
}
