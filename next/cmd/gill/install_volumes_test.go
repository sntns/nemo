//go:build integration

package main_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// The target makes a volume of the type that its bundle asks for, in a directory that has to
// be there first.
func TestInstallTypedVolume(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo kept > /data/file; exec sleep 3600"]
    stop_grace_period: 0s
    volumes: ["data:/data"]
volumes: {data: {x-nemo-volume: {type: disk}}}
`)
		web.volumeTypes = map[string]target.VolumeType{
			"disk": {
				VolumeDriver: target.VolumeDriver{
					Driver: "local",
					Options: map[string]string{
						"type":   "none",
						"o":      "bind",
						"device": "/srv/{{.Stack}}/{{.Name}}",
					},
				},
				Provision: &target.VolumeProvision{
					Directory: "{{.Stack}}/{{.Name}}",
					Volume: target.VolumeDriver{
						Driver: "local",
						Options: map[string]string{
							"type":   "none",
							"o":      "bind",
							"device": "/srv",
						},
					},
				},
			},
		}
		mountedServerFolder := &container.HostConfig{Binds: []string{"/srv:/srv"}}
		defer stack.runShell("rm -r /srv/"+stack.name, mountedServerFolder)

		web.mustRun("install")
		time.Sleep(time.Second)
		if fileContent := stack.runShell("cat /srv/"+stack.name+"/data/file", mountedServerFolder); fileContent != "kept\n" {
			t.Errorf("expected the file of the service in the directory of the volume, got %q", fileContent)
		}
		if web.mustRun("upgrade") {
			t.Error("expected an upgrade to say that it changed nothing")
		}

		web.volumeTypes = map[string]target.VolumeType{"disk": {}}
		web.checkFailure("upgrade", "volume "+stack.name+"_data already exists with different options")
	})
}

// nemo creates a volume of the stack before the first installer runs, but not its
// directory. gill does not change a directory that exists: a service may have given it
// to its own user.
func TestInstallStackVolumeDirectory(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		volumeName := stack.name + "-library"
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo kept > /data/file; exec sleep 3600"]
    stop_grace_period: 0s
    volumes: ["data:/data"]
volumes: {data: {name: `+volumeName+`, x-nemo-volume: {type: disk}}}
`)
		web.stackVolumes = append(web.stackVolumes, volumeName)
		web.volumeTypes = map[string]target.VolumeType{
			"disk": {
				VolumeDriver: target.VolumeDriver{
					Driver:  "local",
					Options: map[string]string{"type": "none", "o": "bind", "device": "/srv/{{.Stack}}/{{.Name}}"},
				},
				Provision: &target.VolumeProvision{
					Directory: "{{.Stack}}/{{.Name}}",
					Volume: target.VolumeDriver{
						Driver:  "local",
						Options: map[string]string{"type": "none", "o": "bind", "device": "/srv"},
					},
				},
			},
		}
		_, err := stack.dockerClient.VolumeCreate(t.Context(), client.VolumeCreateOptions{
			Name:       volumeName,
			Driver:     "local",
			DriverOpts: map[string]string{"type": "none", "o": "bind", "device": "/srv/" + stack.name + "/data"},
			Labels:     map[string]string{labels.Stack: stack.name},
		})
		if err != nil {
			t.Fatal(err)
		}
		mountedServerFolder := &container.HostConfig{Binds: []string{"/srv:/srv"}}
		defer stack.runShell("rm -r /srv/"+stack.name, mountedServerFolder)

		web.mustRun("install")
		time.Sleep(time.Second)
		directory := "/srv/" + stack.name + "/data"
		if fileContent := stack.runShell("cat "+directory+"/file", mountedServerFolder); fileContent != "kept\n" {
			t.Errorf("expected the file of the service in the directory of the volume, got %q", fileContent)
		}

		stack.runShell("chown 1000:1000 "+directory+"; chmod 700 "+directory, mountedServerFolder)
		web.mustRun("upgrade")
		if owner := stack.runShell("stat -c '%u %a' "+directory, mountedServerFolder); owner != "1000 700\n" {
			t.Errorf("expected the directory to keep its owner and its mode, got %q", owner)
		}
	})
}

// newLibraryInstallation describes an installation whose service mounts a volume that nemo
// makes.
func (stack *testStack) newLibraryInstallation() (installation *testInstallation, volumeName string) {
	stack.t.Helper()
	stack.createDefaultNetwork()
	volumeName = stack.name + "-library"
	composeYAML := strings.Replace(sleepYAML, "volumes: {data: }", "volumes: {data: {name: "+volumeName+"}}", 1)
	installation = stack.newInstallation("web", composeYAML)
	installation.parameters["SECONDS"] = "3600"
	installation.stackVolumes = append(installation.stackVolumes, volumeName)
	return installation, volumeName
}

// A volume that nemo made is the stack's: gill mounts it, and leaves it.
func TestInstallStackVolume(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web, volumeName := stack.newLibraryInstallation()
		_, err := stack.dockerClient.VolumeCreate(t.Context(), client.VolumeCreateOptions{
			Name:   volumeName,
			Labels: map[string]string{labels.Stack: stack.name},
		})
		if err != nil {
			t.Fatal(err)
		}

		web.mustRun("install")
		mounts := stack.getRunningContainer("web").Mounts
		if len(mounts) != 1 || mounts[0].Name != volumeName {
			t.Errorf("expected the service to mount %s, got %+v", volumeName, mounts)
		}
		web.checkStatus("Ready")

		web.mustRun("uninstall")
		volumes := stack.listVolumes()
		if len(volumes) != 1 {
			t.Errorf("expected the volume of the stack to stay, alone, got %v", volumes)
		}
		if volumes[volumeName][labels.Installation] != "" {
			t.Errorf("expected the volume to be of no installation, got %v", volumes[volumeName])
		}
	})
}

// gill looks for a volume that nemo makes on compose alone.
func TestInstallWithoutStackVolume(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	web, volumeName := stack.newLibraryInstallation()

	web.checkFailure("install", "volumes.data: volume "+volumeName+" does not exist")

	stack.checkNoServiceLeft()
}

// Nothing is touched if a name is someone else's.
func TestInstallForeignVolume(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		volumeName := stack.name + "_data"
		_, err := stack.dockerClient.VolumeCreate(t.Context(), client.VolumeCreateOptions{
			Name:   volumeName,
			Labels: map[string]string{"whose": "nobody's"},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = stack.dockerClient.VolumeRemove(context.Background(), volumeName, client.VolumeRemoveOptions{})
		})

		web.checkFailure("install", "volume "+volumeName+" already exists but does not belong to stack ")
		stack.checkNoServiceLeft()

		web.mustRun("uninstall")
		_, err = stack.dockerClient.VolumeInspect(t.Context(), volumeName, client.VolumeInspectOptions{})
		if err != nil {
			t.Errorf("expected the volume of someone else to stay, got %v", err)
		}
	})
}
