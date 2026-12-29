package planinput_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/target"
)

// A down that left out an installation that it cannot read would say that it is done.
func TestBuildDownInputProblems(t *testing.T) {
	tests := map[string]struct {
		installations   []string
		changeStack     func(stack *testStack)
		expectedProblem string
	}{
		"none": {},
		"input that cannot be read": {
			changeStack: func(stack *testStack) {
				stack.sourceError = errors.New("vault is sealed")
			},
			expectedProblem: "vault is sealed",
		},
		"bundle that the records do not have": {
			installations: []string{"api"},
			changeStack: func(stack *testStack) {
				stack.stackRecords.Bundles = nil
			},
			expectedProblem: "do not contain the bundle.json with the digest sha256:aa",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stack := newTestStack(t)
			if test.changeStack != nil {
				test.changeStack(stack)
			}

			input := stack.buildDownInput(t, plan.Request{Installations: test.installations})

			checkProblem(t, input.Problems, test.expectedProblem)
		})
	}
}

func TestBuildDownInputUninstall(t *testing.T) {
	stack := newTestStack(t)

	api := stack.buildDownInput(t, plan.Request{Installations: []string{"api"}}).Uninstalls["api"]

	if api.ParametersDigest == "" {
		t.Error("expected a digest of the inputs")
	}
	if api.OutputSources["state"] != "state" {
		t.Errorf("expected the output state to be the value of the parameter state, got %v", api.OutputSources)
	}
	if len(api.MissingInputs.Credentials) > 0 || len(api.MissingInputs.Parameters) > 0 {
		t.Errorf("expected no missing input, got %+v", api.MissingInputs)
	}
	if !slices.Equal(api.UnknownParameters, []string{"db-url"}) || api.DependencySources["db-url"] != "database" {
		t.Errorf("expected db-url, an output of database, to be unknown, got %v from %v", api.UnknownParameters, api.DependencySources)
	}
}

func TestBuildDownInputMissingInputs(t *testing.T) {
	stack := newTestStack(t)
	stack.removeAPIInputs()

	api := stack.buildDownInput(t, plan.Request{Installations: []string{"api"}}).Uninstalls["api"]

	if !slices.Equal(api.MissingInputs.Credentials, []string{"token"}) {
		t.Errorf("expected token to be missing, got %v", api.MissingInputs.Credentials)
	}
	if !slices.Equal(api.MissingInputs.Parameters, []string{"password"}) {
		t.Errorf("expected password to be missing, got %v", api.MissingInputs.Parameters)
	}
}

func TestBuildInputManifestDependencies(t *testing.T) {
	stack := newTestStack(t)
	stack.builder.Manifest.Installations[0].External = &manifest.External{}
	stack.builder.Manifest.Installations[1].Dependencies = map[string]string{"db": "database"}

	tests := map[string]planner.Input{
		"up":   stack.buildUpInput(t),
		"down": stack.buildDownInput(t, plan.Request{}),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if dependencies := input.ManifestDependencies["api"]; !slices.Equal(dependencies, []string{"database"}) {
				t.Errorf("expected api to depend on database, got %v", dependencies)
			}
			if !slices.Equal(input.ExternalInstallations, []string{"database"}) {
				t.Errorf("expected database to be external, got %v", input.ExternalInstallations)
			}
		})
	}
}

// addVolumesAndOpaqueBundle adds volumes of this stack and of others, and has web run a
// bundle that drives no Docker, so whose images are not on the target.
func addVolumesAndOpaqueBundle(stack *testStack) {
	stack.target.AddInstallationVolume("shop", "api", target.Volume{Name: "shop_uploads"})
	stack.target.AddVolume("shop", target.Volume{Name: "shop_shared"})
	stack.target.AddVolume("blog", target.Volume{Name: "blog_data"})
	stack.target.AddVolume("", target.Volume{Name: "mine"})
	stack.stackRecords.Bundles["sha256:bb"] = []byte(strings.Replace(apiBundleJSON, `"requiredExtensions": ["io.cnab.docker"],`, "", 1))
	stack.stackRecords.Installations["web"].Bundle.Digest = "sha256:bb"
}

func TestBuildDownInputKeepsVolumesAndImages(t *testing.T) {
	stack := newTestStack(t)
	addVolumesAndOpaqueBundle(stack)

	input := stack.buildDownInput(t, plan.Request{})

	if input.RemovableVolumes != nil {
		t.Errorf("expected no volume, got %v", input.RemovableVolumes)
	}
	if input.Images != nil {
		t.Errorf("expected no image, got %v", input.Images)
	}
}

func TestBuildDownInputRemoveVolumesAndImages(t *testing.T) {
	stack := newTestStack(t)
	addVolumesAndOpaqueBundle(stack)

	input := stack.buildDownInput(t, plan.Request{RemoveVolumes: true, RemoveImages: true})

	expectedVolumes := []target.VolumeSummary{
		{Name: "shop_shared"},
		{Name: "shop_uploads", Installation: "api"},
	}
	if !slices.Equal(input.RemovableVolumes, expectedVolumes) {
		t.Errorf("expected volumes %v, got %v", expectedVolumes, input.RemovableVolumes)
	}
	expectedImages := []string{"registry.example.com/shop/api:1.4.0-installer"}
	if len(input.Images) != 1 || !slices.Equal(input.Images["api"], expectedImages) {
		t.Errorf("expected images %v of api alone, got %v", expectedImages, input.Images)
	}
}

func TestBuildDownInputRemoveImagesUnsupported(t *testing.T) {
	stack := newTestStack(t)
	stack.builder.ImageRemover = nil

	problems := stack.buildDownInput(t, plan.Request{RemoveImages: true}).Problems

	checkProblem(t, problems, "removing images is not supported on a swarm target")
	if !errors.Is(problems, errdefs.ErrUnsupported) {
		t.Errorf("expected ErrUnsupported, got %v", problems)
	}
	if problems[0].Remedy.Code != errdefs.RemedyKeepImages {
		t.Errorf("expected remedy %s, got %v", errdefs.RemedyKeepImages, problems[0].Remedy)
	}
}

// nemo created the network and the volumes, and the manifest then said that they are
// external: they keep the label of the stack, but nemo must not remove them.
func TestBuildInputHandedOverResources(t *testing.T) {
	stack := newTestStack(t)
	stack.addNetwork(t, target.Network{Name: "shop_edge"})
	stack.addNetwork(t, target.Network{Name: "shop_mesh"})
	stack.addNetwork(t, target.Network{Name: "shop_unused"})
	stack.target.AddInstallationVolume("shop", "", target.Volume{Name: "shop_data"})
	stack.target.AddInstallationVolume("shop", "api", target.Volume{Name: "logs"})
	stack.target.AddInstallationVolume("shop", "", target.Volume{Name: "shop_cache"})
	stack.builder.Manifest.Networks = map[string]manifest.Network{
		"edge": {External: new(true), Name: "shop_edge"},
		"mesh": {External: new(false), Name: "shop_unused"},
	}
	stack.builder.Manifest.Volumes = map[string]manifest.Volume{
		"data": {External: new(true), Name: "shop_data"},
		"logs": {External: new(true)},
	}
	apiBundle := stack.manifestBundles.Bundles["api"]
	apiBundle.HandedOverNetworks = []string{"shop_mesh"}
	stack.manifestBundles.Bundles["api"] = apiBundle

	var upNetworks []string
	for _, network := range stack.buildUpInput(t).Networks {
		upNetworks = append(upNetworks, network.Name)
	}
	slices.Sort(upNetworks)
	if expectedNetworks := []string{"shop_default", "shop_unused"}; !slices.Equal(upNetworks, expectedNetworks) {
		t.Errorf("expected an up to consider the networks %v, got %v", expectedNetworks, upNetworks)
	}

	downInput := stack.buildDownInput(t, plan.Request{RemoveVolumes: true})
	for _, network := range downInput.Networks {
		if network.Name == "shop_edge" {
			t.Error("expected a down to leave the network shop_edge")
		}
	}
	expectedVolumes := []target.VolumeSummary{{Name: "shop_cache"}}
	if !slices.Equal(downInput.RemovableVolumes, expectedVolumes) {
		t.Errorf("expected the removable volumes %v, got %v", expectedVolumes, downInput.RemovableVolumes)
	}
}
