package planner_test

import (
	"testing"

	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

func testPlanDown(t *testing.T, tests []planTestCase) {
	t.Helper()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := newShopInput(plan.PolicyConverge)
			if test.changeInput != nil {
				test.changeInput(&input)
			}
			madePlan, err := planner.PlanDown(input)
			checkPlan(t, test, madePlan, err)
		})
	}
}

func TestPlanDown(t *testing.T) {
	setDown := func(input *planner.Input) {
		addNetwork(input).DeclaredBy = nil
		input.Direction = plan.DirectionDown
		input.Desired = nil
	}
	addRemovableVolumes := func(input *planner.Input) {
		input.RemovableVolumes = []target.VolumeSummary{
			{Name: "shop_shared"},
			{Name: "shop_uploads", Installation: "api"},
			{Name: "shop_data", Installation: "database"},
			{Name: "shop_old", Installation: "gone"},
		}
	}
	testPlanDown(t, []planTestCase{
		{
			name:        "dependants first, a stack object after its last user",
			changeInput: setDown,
			expectedNodes: []string{
				"installation:api uninstall requested",
				"installation:database uninstall requested after: installation:api",
				"network:shop_default remove unused after: installation:database",
			},
		},
		{
			name: "a network that something outside the stack uses stays, and it says so",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Networks[0].OtherUsers = []string{"debug"}
			},
			expectedNodes: []string{
				"installation:api uninstall requested",
				"installation:database uninstall requested after: installation:api",
			},
			expectedWarning: "network shop_default: the stack does not need this network any more, but it is not removed because it is used by debug",
		},
		{
			name: "it uninstalls nothing of what another target has",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Target = otherTarget
				input.Records.SelectTarget(otherTarget)
			},
			expectedNodes:   nil,
			expectedWarning: "shop: no installation of the stack is installed: nothing to uninstall",
		},
		{
			name: "one installation: the object stays for the other",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Installations = []string{"api"}
			},
			expectedNodes: []string{"installation:api uninstall requested"},
		},
		{
			name: "a down that asks for them removes the volumes on the target and the images of the bundles, after everything else",
			changeInput: func(input *planner.Input) {
				setDown(input)
				addRemovableVolumes(input)
				input.Images = map[string][]string{"api": {"api:1", "proxy:1"}, "database": {"postgres:16", "proxy:1"}}
			},
			expectedNodes: []string{
				"installation:api uninstall requested",
				"installation:database uninstall requested after: installation:api",
				"network:shop_default remove unused after: installation:database",
				"volume:shop_data remove requested after: installation:database",
				"volume:shop_old remove requested after: installation:database",
				"volume:shop_shared remove requested after: installation:database",
				"volume:shop_uploads remove requested after: installation:database",
				"image:api:1 remove requested after: installation:database",
				"image:postgres:16 remove requested after: installation:database",
				"image:proxy:1 remove requested after: installation:database",
			},
		},
		{
			name: "of one installation, a down removes what is its alone",
			changeInput: func(input *planner.Input) {
				setDown(input)
				addRemovableVolumes(input)
				input.Installations = []string{"api"}
				input.Images = map[string][]string{"api": {"api:1", "proxy:1"}, "database": {"postgres:16", "proxy:1"}, "gone": {"gone:1"}}
			},
			expectedNodes: []string{
				"installation:api uninstall requested",
				"volume:shop_uploads remove requested after: installation:api",
				"image:api:1 remove requested after: installation:api",
			},
		},
		{
			name: "once all is uninstalled, a down still removes what is left there",
			changeInput: func(input *planner.Input) {
				setDown(input)
				addRemovableVolumes(input)
				for _, installation := range input.Records.Installations {
					installation.LastAppliedRun.Action = records.ActionUninstall
					installation.Installed = false
				}
				input.Images = map[string][]string{"database": {"postgres:16"}}
				input.RemovableVolumes = input.RemovableVolumes[:1]
				input.Networks[0].UsedBy = nil
			},
			expectedNodes: []string{
				"network:shop_default remove unused", "volume:shop_shared remove requested", "image:postgres:16 remove requested",
			},
		},
		{
			name: "an installer of the installation still running stops its uninstall",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.RunningInstallers = []planner.RunningInstaller{{Installation: "database", ID: "01JFZ", Name: "nemo-run", Action: "upgrade", StartedAt: "2026-12-01 10:00"}}
			},
			expectedError: "database: the installer is still running (nemo-run, run 01JFZ, upgrade since 2026-12-01 10:00)",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a parameter its uninstall requires, given nowhere",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Uninstalls["api"] = planner.UninstallInput{MissingInputs: plan.InputNames{Parameters: []string{"password"}}}
			},
			expectedError: "api: parameter password is required to uninstall but was not provided",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: "api",
				Inputs:       []string{"password"},
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "an uninstall that needs an output that is not in the records",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Uninstalls["api"] = planner.UninstallInput{
					DependencySources: map[string]string{"db-url": "database"},
					UnknownParameters: []string{"db-url"},
				}
			},
			expectedError: "api: parameter db-url takes an output of database, but this output is not in the records\n  The uninstall of api needs this parameter.",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: "api",
				Inputs:       []string{"db-url"},
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "an uninstall that needs an output whose recorded value is not valid",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Uninstalls["api"] = planner.UninstallInput{
					DependencySources: map[string]string{"db-port": "database"},
					UnknownParameters: []string{"db-port"},
					InvalidOutputs:    map[string]string{"db-port": "not an integer"},
				}
			},
			expectedError: "api: parameter db-port takes an output of database, which is not valid: not an integer",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "an uninstall that needs an output that an external installation does not give",
			changeInput: func(input *planner.Input) {
				setDown(input)
				delete(input.Records.Installations, "database")
				input.ExternalInstallations = []string{"database"}
				input.Uninstalls["api"] = planner.UninstallInput{
					DependencySources: map[string]string{"db-url": "database"},
					UnknownParameters: []string{"db-url"},
				}
			},
			expectedError: "api: parameter db-url takes an output of database, which is external and does not give this output",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveOutput,
				Installation: "database",
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "an uninstall that starts from no outputs says so",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Installations = []string{"api"}
				input.Uninstalls["api"] = planner.UninstallInput{OutputSources: map[string]string{"porter-state": "porter-state"}}
				input.Records.Installations["api"].Outputs = map[string]records.Output{"porter-state": {LostRunID: "01JFX"}}
			},
			expectedNodes:   []string{"installation:api uninstall requested"},
			expectedWarning: "api: could not read the last value of output porter-state (run 01JFX), so the uninstall runs without this value",
		},
		{
			name: "a stack with no records: nothing, and a warning",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Records = nil
			},
			expectedNodes:   nil,
			expectedWarning: "shop: the stack has no records: nothing to uninstall",
		},
		{
			name: "with no records, and services of the stack there, it is refused",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Records = nil
				input.InstallationsWithServices = []string{"api"}
			},
			expectedError:  "shop: no installation is recorded here, but services of api are running on swarm k2x9",
			expectedRemedy: errdefs.Remedy{Code: errdefs.RemedyFindRecords},
			expectedKind:   errdefs.ErrPrecondition,
		},
		{
			name: "services that nemo 0.21 installed are refused: this nemo cannot remove them",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Records = nil
				input.ServicesWithoutInstallation = []string{"api"}
			},
			expectedError: "shop: services api of the stack are on swarm k2x9, but this version of nemo did not install them. If nemo 0.21 or earlier did, first run nemo down with that version. Otherwise, remove them",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a name the records do not hold is refused",
			changeInput: func(input *planner.Input) {
				setDown(input)
				input.Installations = []string{"web"}
			},
			expectedError: "web: installation web not found in the records",
			expectedKind:  errdefs.ErrInvalid,
		},
	})
}
