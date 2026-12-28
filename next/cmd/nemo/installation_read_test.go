package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
)

var errUnreachable = errors.New("cannot connect to the Docker daemon")

func TestInstallationList(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustFail("no records found for stack shop", "installation", "ls", "-f", shopFile)
	env.mustFail("stack shpo not found: to list the stacks, run nemo stack ls", "installation", "ls", "--stack", "shpo")
	env.mustFail("stack shpo not found: to list the stacks, run nemo stack ls", "installation", "runs", "api", "--stack", "shpo")

	env.mustRun("up", "-f", shopFile)
	env.mustRun("down", "web", "-f", shopFile)

	// The records are enough: the target may be out of reach.
	env.targetError = errUnreachable
	list := env.mustRun("installation", "ls", "-f", shopFile).stdout
	assertContains(t, list,
		"INSTALLATION  VERSION  LAST RUN           WHEN                 BUNDLE\n",
		"api           1.4.0    install succeeded  ",
		"  docker://registry.example.com/shop/api:1.4.0\n",
		"database      16.2.0   install succeeded  ",
	)
	assertNotContains(t, list, "web", "TARGET")

	withUninstalled := env.mustRun("installation", "ls", "--all", "-f", shopFile).stdout
	assertContains(t, withUninstalled, "web           1.4.0    uninstall succeeded  ")

	var installations []struct {
		Name      string
		Installed bool
		Target    records.TargetID
	}
	jsonList := env.mustRun("installation", "ls", "-f", shopFile, "--format", "json").stdout
	if err := json.Unmarshal([]byte(jsonList), &installations); err != nil {
		t.Fatal(err)
	}
	if len(installations) != 2 || installations[0].Name != "api" || !installations[0].Installed || installations[0].Target.ID != "k2x9" {
		t.Errorf("expected api and database, got %+v", installations)
	}
	assertNotContains(t, jsonList, "postgres://")
}

func TestInstallationInspect(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.targetError = errUnreachable

	api := env.mustRun("installation", "inspect", "api", "-f", shopFile).stdout
	assertContains(t, api,
		"Name:      api\n",
		"Bundle:    docker://registry.example.com/shop/api:1.4.0\n",
		"Version:   1.4.0\n",
		"Digest:    sha256:",
		"Target:    swarm:k2x9\n",
		"Last run:  install succeeded, ",
		"\nPARAMETER  VALUE\n",
		"log-level  info\n",
		"\nDEPENDENCY  INSTALLATION\ndb          database\n",
	)
	database := env.mustRun("installation", "inspect", "database", "-f", shopFile).stdout
	assertContains(t, database, "\nOUTPUT  VALUE\nurl     postgres://shop_database:5432\n")
	web := env.mustRun("installation", "inspect", "web", "-f", shopFile).stdout
	assertContains(t, web, "\nCREDENTIAL\ntls-key\n")
	assertNotContains(t, web, "s3cr3t")

	env.mustFail("installation cache not found in the records: to list the installations, run nemo installation ls -f", "installation", "inspect", "cache", "-f", shopFile)
}

func TestInstallationOutputs(t *testing.T) {
	env := newTestEnv(t)
	vaultFile := env.installVault()
	env.handleVault(driver.Exit{Outputs: map[string][]byte{
		"receipt": []byte("sealed \x1b[2Jby ana"),
		"key":     []byte("k3y\x00\n"),
	}})
	env.mustRun("installation", "invoke", "vault", "seal", "-f", vaultFile)
	env.targetError = errUnreachable

	outputs := env.mustRun("installation", "outputs", "vault", "-f", vaultFile).stdout
	if expected := "OUTPUT   VALUE\nkey      (sensitive)\nreceipt  sealed by ana\n"; outputs != expected {
		t.Errorf("expected %q, got %q", expected, outputs)
	}

	// One output is printed as it is, for a file or a variable of a script.
	key := env.mustRun("installation", "outputs", "vault", "key", "-f", vaultFile).stdout
	if key != "k3y\x00\n" {
		t.Errorf("expected the value as the bundle wrote it, got %q", key)
	}

	jsonOutputs := env.mustRun("installation", "outputs", "vault", "-f", vaultFile, "--format", "json").stdout
	var decodedOutputs map[string]struct {
		Value     string
		Sensitive bool
	}
	if err := json.Unmarshal([]byte(jsonOutputs), &decodedOutputs); err != nil {
		t.Fatal(err)
	}
	if decodedOutputs["key"].Value != "k3y\x00\n" || !decodedOutputs["key"].Sensitive || decodedOutputs["receipt"].Sensitive {
		t.Errorf("expected the values and which one is sensitive, got %+v", decodedOutputs)
	}
	jsonKey := env.mustRun("installation", "outputs", "vault", "key", "-f", vaultFile, "--format", "json").stdout
	assertContains(t, jsonKey, `"value": "k3y\u0000\n"`, `"sensitive": true`)

	env.mustFail("installation vault has no output url: its outputs are key, receipt", "installation", "outputs", "vault", "url", "-f", vaultFile)
}

func TestInstallationWithoutOutputs(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.mustFail("installation api has no output", "installation", "outputs", "api", "url", "-f", shopFile)
	result := env.mustRun("installation", "outputs", "api", "-f", shopFile)
	if result.stdout != "OUTPUT  VALUE\n" {
		t.Errorf("expected an empty table, got %q", result.stdout)
	}
	jsonResult := env.mustRun("installation", "outputs", "api", "-f", shopFile, "--format", "json")
	if strings.TrimSpace(jsonResult.stdout) != "{}" {
		t.Errorf("expected {}, got %q", jsonResult.stdout)
	}
}

// The output of one target must never be taken for that of another one.
func TestInstallationOnTwoTargets(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	env.mustRun("up", "-f", shopFile)
	env.targetError = errUnreachable

	assertContains(t, env.mustRun("installation", "ls", "-f", shopFile).stdout, "TARGET", "swarm:k2x9", "swarm:p7q1")
	for _, args := range [][]string{
		{"installation", "outputs", "database", "url", "-f", shopFile},
		{"installation", "inspect", "database", "-f", shopFile},
	} {
		env.mustFail("installation database is on several targets, swarm:k2x9 and swarm:p7q1: choose one with --target", args...)
		env.mustRun(append(args, "--target", "swarm:k2x9")...)
	}
	assertContains(t, env.mustRun("installation", "inspect", "database", "--target", "swarm:p7", "-f", shopFile).stdout, "swarm:p7q1")

	// It is uninstalled from one of them: the other one needs no choice.
	env.targetError = nil
	env.mustRun("down", "database", "api", "-f", shopFile)
	env.targetError = errUnreachable
	assertContains(t, env.mustRun("installation", "inspect", "database", "-f", shopFile).stdout, "swarm:k2x9", "install succeeded")
	assertContains(t, env.mustRun("installation", "inspect", "database", "--target", "swarm:p7", "-f", shopFile).stdout, "uninstall succeeded")
	env.mustFail("stack shop has no target named swarm:zz", "installation", "inspect", "database", "--target", "swarm:zz", "-f", shopFile)
}

// A script must not take a former value for the current one, nor an empty text for a value.
func TestInstallationOutputsLost(t *testing.T) {
	env := newTestEnv(t)
	vaultFile := env.installVault()
	env.handleVault(driver.Exit{LostOutputs: []string{"key", "receipt"}})
	env.runCommand("installation", "invoke", "vault", "seal", "-f", vaultFile)
	assertContains(t, env.mustRun("installation", "outputs", "vault", "-f", vaultFile).stdout, "receipt  (lost)")
	env.mustFail("the value of output receipt was lost: the next run of vault gives it again", "installation", "outputs", "vault", "receipt", "-f", vaultFile)

	env.handleVault(driver.Exit{Outputs: map[string][]byte{"key": []byte("k3y"), "receipt": []byte("by ana")}})
	env.mustRun("installation", "invoke", "vault", "seal", "-f", vaultFile)
	env.handleVault(driver.Exit{LostOutputs: []string{"key", "receipt"}})
	env.runCommand("installation", "invoke", "vault", "seal", "-f", vaultFile)
	assertContains(t, env.mustRun("installation", "outputs", "vault", "-f", vaultFile).stdout, "receipt  by ana (outdated: the last run may have changed it)")
	receipt := env.mustRun("installation", "outputs", "vault", "receipt", "-f", vaultFile)
	if receipt.stdout != "by ana" {
		t.Errorf("expected the former value, got %q", receipt.stdout)
	}
	assertContains(t, receipt.stderr, "warning: output receipt may be outdated")
	assertContains(t, env.mustRun("installation", "outputs", "vault", "receipt", "-f", vaultFile, "--format", "json").stdout, `"outdated": true`)
}

func TestInstallationReadAfterFailure(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.handleInstaller("api", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: -1, Message: "the pod of the installer no longer exists"}
	})
	env.runCommand("up", "-f", shopFile)
	assertContains(t, env.mustRun("installation", "ls", "-f", shopFile).stdout, "api           1.4.0    install failed")
	assertContains(t, env.mustRun("installation", "inspect", "api", "-f", shopFile).stdout, "Message:   the pod of the installer no longer exists\n")
	var installations []struct {
		Name      string
		Installed bool
	}
	jsonList := env.mustRun("installation", "ls", "-f", shopFile, "--format", "json").stdout
	if err := json.Unmarshal([]byte(jsonList), &installations); err != nil {
		t.Fatal(err)
	}
	for _, installation := range installations {
		if installation.Installed != (installation.Name != "api") {
			t.Errorf("expected only api not to be installed, got %+v", installation)
		}
	}
}

func TestInstallationListDuringFirstInstall(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	started, release := env.blockInstaller("database", driver.Exit{})
	up := env.startCommand("up", "database", "-f", shopFile)
	<-started
	list := env.mustRun("installation", "ls", "-f", shopFile).stdout
	close(release)
	assertContains(t, list, "database      16.2.0   install running  since ")
	assertSucceeded(t, []string{"up"}, <-up)
}

// Until the next up, the records are still where they were.
func TestInstallationReadBeforeRecordsMove(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.writeFile("shop.yaml", bucketYAML)
	assertContains(t, env.mustRun("installation", "ls", "-f", shopFile).stdout, "database")
	if url := env.mustRun("installation", "outputs", "database", "url", "-f", shopFile).stdout; url != "postgres://shop_database:5432" {
		t.Errorf("expected the output of the records of the home, got %q", url)
	}
}
