package planner_test

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/plan/plantest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/status"
	"github.com/sntns/nemo/pkg/target"
)

func testPlanUp(t *testing.T, policy plan.Policy, tests []planTestCase) {
	t.Helper()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := newShopInput(policy)
			if test.changeInput != nil {
				test.changeInput(&input)
			}
			madePlan, err := planner.PlanUp(input)
			checkPlan(t, test, madePlan, err)
		})
	}
}

func TestPlanUpConverge(t *testing.T) {
	testPlanUp(t, plan.PolicyConverge, []planTestCase{
		{
			name: "nothing changed, every installed installation converges",
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "in the manifest and not in the records: install",
			changeInput: func(input *planner.Input) {
				input.Desired = append(input.Desired, planner.DesiredInstallation{Name: "web", Bundle: newBundleRef("registry.example.com/shop/web", "1.4.0", 'w')})
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:web install new",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "services of the stack that are not in the records: a warning, and an install over them",
			changeInput: func(input *planner.Input) {
				input.Desired = input.Desired[:1]
				input.Records = nil
				input.InstallationsWithServices = []string{"api", "database"}
			},
			expectedNodes: []string{"installation:database install new"},
			expectedWarning: "shop: no installation is recorded here, but services of api, database are running on swarm k2x9\n" +
				"  They will be installed again. If the stack has records in another location (the folder NEMO_HOME, by default ~/.nemo, of another user or computer, a Terraform state, or a shared location), those records will not be updated.",
		},
		{
			name: "services of the stack, and an up that must create it: no warning, because it does not install over them",
			changeInput: func(input *planner.Input) {
				input.CreateOnly = true
				input.Desired = input.Desired[:1]
				input.Records = nil
				input.InstallationsWithServices = []string{"api", "database"}
			},
			expectedNodes: []string{"installation:database install new"},
		},
		{
			name: "services that nemo 0.21 installed are refused: its networks and names are those of the new ones",
			changeInput: func(input *planner.Input) {
				input.Records = nil
				input.ServicesWithoutInstallation = []string{"api", "db"}
			},
			expectedError: "shop: services api, db of the stack are on swarm k2x9, but this version of nemo did not install them. If nemo 0.21 or earlier did, first run nemo down with that version. Otherwise, remove them",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "recorded as uninstalled: install",
			changeInput: func(input *planner.Input) {
				database := input.Records.Installations["database"]
				database.LastAppliedRun = records.Run{Action: records.ActionUninstall, Status: records.Succeeded}
				database.Installed = false
			},
			expectedNodes: []string{
				"installation:database install new",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "dropped from the manifest, uninstalled with its recorded bundle after every install and upgrade",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy")
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
				"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0) after: installation:api, installation:database",
			},
		},
		{
			name: "a dropped installation whose uninstall needs an output that is not in the records",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy")
				input.Policy = plan.PolicyOnChange
				input.Uninstalls["legacy"] = planner.UninstallInput{
					DependencySources: map[string]string{"db-url": "database"},
					UnknownParameters: []string{"db-url"},
				}
			},
			expectedError: "legacy: parameter db-url takes an output of database, but this output is not in the records",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: "legacy",
				Inputs:       []string{"db-url"},
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "a dropped installation whose uninstall needs an output that an upgrade records before",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy")
				input.Uninstalls["legacy"] = planner.UninstallInput{
					DependencySources: map[string]string{"db-url": "database"},
					UnknownParameters: []string{"db-url"},
				}
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
				"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0) after: installation:api, installation:database",
			},
		},
		{
			name: "a credential removed with its block",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy", "vendor-token")
			},
			expectedError: "legacy: credential vendor-token is required to uninstall but was not provided\n  The records do not contain credentials, and credential vendor-token is not in shop.yaml.",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredentialAgain,
				Installation: "legacy",
				Inputs:       []string{"vendor-token"},
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "the stack-level credential still given lets the uninstall run",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy")
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
				"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0) after: installation:api, installation:database",
			},
		},
		{
			name: "a scoped up plans no uninstall: dropped installations wait for a whole-stack up",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy", "vendor-token")
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "a dropped installation that conflicts with one being installed goes first",
			changeInput: func(input *planner.Input) {
				old := newBundleRef("registry.example.com/shop/frontend", "0.9.0", 'f')
				input.Records.Installations["frontend"] = newRecordedInstallation(old, nil, nil)
				input.Uninstalls = map[string]planner.UninstallInput{"frontend": {ServiceNames: []string{"web"}}}
				input.Desired = append(input.Desired, planner.DesiredInstallation{Name: "web", Bundle: newBundleRef("registry.example.com/shop/web", "1.4.0", 'w'), ServiceNames: []string{"web"}})
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:frontend uninstall removed from shop.yaml (installed bundle: registry.example.com/shop/frontend 0.9.0)",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
				"installation:web install new after: installation:frontend",
			},
		},
		{
			name: "a dropped one that conflicts goes first, and so does what was dropped with it and depends on it",
			changeInput: func(input *planner.Input) {
				input.Desired = []planner.DesiredInstallation{{Name: "pg", Bundle: input.Desired[0].Bundle, ServiceNames: []string{"database"}}, {Name: "web", Bundle: newBundleRef("registry.example.com/shop/web", "1.4.0", 'w')}}
				input.Uninstalls = map[string]planner.UninstallInput{"database": {ServiceNames: []string{"database"}}, "api": {ServiceNames: []string{"api"}}, "legacy": {}}
				addDroppedInstallation(input, "vendor.example.com/legacy")
			},
			expectedNodes: []string{
				"installation:api uninstall removed from shop.yaml (installed bundle: registry.example.com/shop/api 1.4.0)",
				"installation:web install new",
				"installation:database uninstall removed from shop.yaml (installed bundle: registry.example.com/shop/database 16.2.0) after: installation:api",
				"installation:pg install new after: installation:database",
				"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0) after: installation:pg, installation:web",
			},
		},
		{
			name: "external now, and recorded as installed: uninstalled after its dependants",
			changeInput: func(input *planner.Input) {
				input.Desired[0] = planner.DesiredInstallation{Name: "database", External: true}
				input.Desired[1].DependencySources = nil
			},
			expectedNodes: []string{
				"installation:api upgrade runs at every up",
				"installation:database uninstall database became external after: installation:api",
			},
		},
		{
			name: "in both, never installed successfully: install",
			changeInput: func(input *planner.Input) {
				database := input.Records.Installations["database"]
				database.LastAppliedRun = records.Run{Action: "install", Status: records.Failed}
				database.Installed = false
			},
			expectedNodes: []string{
				"installation:database install last install failed",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "the causes when inputs changed",
			changeInput: func(input *planner.Input) {
				input.Desired[1].Bundle = newBundleRef("registry.example.com/shop/api", "1.5.0", 'b')
				input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
				input.Desired[1].DependencySources = nil
				input.Records.Installations["database"].LastAppliedRun.Status = records.Failed
			},
			expectedNodes: []string{
				"installation:database upgrade last upgrade failed",
				"installation:api upgrade bundle 1.4.0 → 1.5.0; parameter log-level: info → debug after: installation:database",
			},
		},
		{
			name: "an installer of the installation still running stops the plan, named with its start",
			changeInput: func(input *planner.Input) {
				input.RunningInstallers = []planner.RunningInstaller{{Installation: "api", ID: "01JG3", Name: "nemo-run.shop.api.5d1c0e9a7b42", Action: "upgrade", StartedAt: "12:03"}}
			},
			expectedError: "api: the installer is still running (nemo-run.shop.api.5d1c0e9a7b42, run 01JG3, upgrade since 12:03): wait until it ends, or stop it with",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a name neither the manifest nor the records contain is refused",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"databse"}
			},
			expectedError: "databse: installation databse not found in shop.yaml or in the records",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "a secret that changed, a parameter's or a credential's",
			changeInput: func(input *planner.Input) {
				input.Records.Installations["api"].Inputs.Parameters["payment-key"] = newSecretInput("91")
				input.Records.Installations["api"].Inputs.Credentials = map[string]records.InputValue{"token": newSecretInput("93"), "tls-key": {Version: "1"}, "had": newSecretInput("95")}
				input.Desired[1].Parameters["payment-key"] = newSecretInput("92")
				input.Desired[1].Credentials = map[string]records.InputValue{"token": newSecretInput("94"), "tls-key": {Version: "2"}, "new": newSecretInput("96")}
				input.Desired[1].DependencySources = nil
				input.Installations = []string{"api"}
			},
			expectedNodes: []string{"installation:api upgrade parameter payment-key changed; credential had changed; credential new changed; credential tls-key changed; credential token changed"},
		},
		{
			name: "a parameter that is a secret since: its former value may be the secret",
			changeInput: func(input *planner.Input) {
				input.Desired[1].Parameters["log-level"] = newSecretInput("92")
				input.Desired[1].DependencySources = nil
				input.Installations = []string{"api"}
			},
			expectedNodes: []string{"installation:api upgrade parameter log-level changed"},
		},
		{
			name: "--force-recreate reruns the targeted installations",
			changeInput: func(input *planner.Input) {
				input.ForceRecreate = []string{"database"}
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade force recreate"},
		},
		{
			name: "a missing stack network is created before its users",
			changeInput: func(input *planner.Input) {
				network := addChangedNetwork(input)
				network.Inspection = target.NetworkInspection{}
				network.UsedBy = nil
				input.Desired[1].DependencySources = nil
			},
			expectedNodes: []string{
				"network:shop_default create missing",
				"installation:database upgrade network shop_default changed after: network:shop_default",
				"installation:api upgrade network shop_default changed after: installation:database, network:shop_default",
			},
		},
		{
			name: "a changed one is made again under the stack's own services, and all of them are upgraded after it",
			changeInput: func(input *planner.Input) {
				addChangedNetwork(input)
				input.Desired[1].DependencySources = nil
			},
			expectedNodes: []string{
				"network:shop_default recreate declaration changed",
				"installation:database upgrade network shop_default changed after: network:shop_default",
				"installation:api upgrade network shop_default changed after: installation:database, network:shop_default",
			},
		},
		{
			name: "one that an installation the command does not name is on stays, and it says so",
			changeInput: func(input *planner.Input) {
				addChangedNetwork(input)
				input.Desired[1].DependencySources = nil
				input.Desired[1].ObjectIDs["network:shop_default"] = input.Networks[0].Inspection.ID
				input.Networks[0].UsedByIgnored = []string{"database"}
				input.Installations = []string{"api"}
			},
			expectedNodes:   []string{"installation:api upgrade runs at every up"},
			expectedWarning: `network shop_default: the declaration changed (internal "false", now "true"), but the network is not recreated, because database uses it and is not named in this command. To recreate the network, run nemo up for the whole stack`,
		},
		{
			name: "every setting of a network that changed is named",
			changeInput: func(input *planner.Input) {
				addChangedNetwork(input)
				input.Desired[1].DependencySources = nil
				input.Desired[1].ObjectIDs["network:shop_default"] = input.Networks[0].Inspection.ID
				input.Networks[0].UsedByIgnored = []string{"database"}
				input.Networks[0].Internal = false
				input.Networks[0].Attachable = true
				input.Networks[0].EnableIPv4 = new(false)
				input.Networks[0].EnableIPv6 = new(true)
				input.Networks[0].IPAM.Pools = []target.IPAMPool{{Subnet: netip.MustParsePrefix("10.86.0.0/16")}}
				input.Networks[0].Labels = map[string]string{"team": "shop"}
				input.Installations = []string{"api"}
			},
			expectedNodes:   []string{"installation:api upgrade runs at every up"},
			expectedWarning: `network shop_default: the declaration changed (attachable "false", now "true"; enable_ipv4 "", now "false"; enable_ipv6 "", now "true"; ipam; label team "", now "shop"), but the network is not recreated, because database uses it and is not named in this command. To recreate the network, run nemo up for the whole stack`,
		},
		{
			name: "a stack network of the same name not labelled with the stack is refused",
			changeInput: func(input *planner.Input) {
				input.Networks = []planner.Network{
					{
						Network:    target.Network{Name: "shop_default"},
						DeclaredBy: []string{"api"},
						Inspection: target.NetworkInspection{Exists: true},
					},
				}
			},
			expectedError: "network shop_default: this network already exists but does not belong to stack shop",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a volume of the same name not labelled with the stack is refused",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data"},
						DeclaredBy: []string{"api"},
						Inspection: target.VolumeInspection{Exists: true},
					},
				}
			},
			expectedError: "volume shop_data: this volume already exists but does not belong to stack shop",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "an object of the manifest that no installation uses is not made",
			changeInput: func(input *planner.Input) {
				input.Networks = []planner.Network{{Network: target.Network{Name: "shop_default"}}}
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "a network its user declares no more stays until the records say so: its old tasks may be on it",
			changeInput: func(input *planner.Input) {
				addNetwork(input).DeclaredBy = nil
				input.Desired[0].ObjectIDs = nil
				delete(input.Records.Installations["api"].Inputs.ObjectIDs, "network:shop_default")
				input.Networks[0].UsedBy = nil
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "one that a service is on stays, whatever the records say",
			changeInput: func(input *planner.Input) {
				network := addNetwork(input)
				network.DeclaredBy = nil
				network.UsedBy = []string{"api"}
				input.Installations = []string{"database"}
				for _, name := range []string{"api", "database"} {
					input.Records.Installations[name].Inputs.ObjectIDs = nil
				}
				input.Desired[0].ObjectIDs = nil
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "one that nothing is on is removed, once all else is done",
			changeInput: func(input *planner.Input) {
				input.Networks = []planner.Network{
					{
						Network:    target.Network{Name: "shop_back"},
						Inspection: target.NetworkInspection{Exists: true, OwnedByStack: true, ID: "id-2"},
					},
				}
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up", "network:shop_back remove unused after: installation:database"},
		},
		{
			name: "one that became external, and whose service another takes, goes between those that leave it and that one",
			changeInput: func(input *planner.Input) {
				input.Desired[0] = planner.DesiredInstallation{Name: "database", External: true}
				input.Desired = append(input.Desired, planner.DesiredInstallation{Name: "web", Bundle: newBundleRef("registry.example.com/shop/web", "1.4.0", 'w'), ServiceNames: []string{"database"}})
				input.Uninstalls["database"] = planner.UninstallInput{ServiceNames: []string{"database"}}
			},
			expectedNodes: []string{
				"installation:api upgrade runs at every up",
				"installation:database uninstall database became external after: installation:api",
				"installation:web install new after: installation:database",
			},
		},
		{
			name: "what gathering found wrong refuses the plan",
			changeInput: func(input *planner.Input) {
				input.Desired[1].Ignored = true
				input.Problems = errdefs.Diagnostics{{Severity: errdefs.SeverityError, Subject: "api", Kind: errdefs.ErrInvalid, Summary: "dependency cache (, bound to none"}}
			},
			expectedError: "api: dependency cache (, bound to none",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one named alone that became external is uninstalled",
			changeInput: func(input *planner.Input) {
				input.Desired[0] = planner.DesiredInstallation{Name: "database", External: true}
				input.Installations = []string{"database"}
			},
			expectedNodes:   []string{"installation:database uninstall database became external"},
			expectedWarning: "api: stays installed, but depends on database, which this command uninstalls",
		},
		{
			name: "an upgrade that starts from older outputs says so",
			changeInput: func(input *planner.Input) {
				input.Desired[1].OutputSources = map[string]string{"porter-state": "porter-state"}
				input.Records.Installations["api"].Outputs = map[string]records.Output{"porter-state": {RunID: "01JFA", LostRunID: "01JFX"}}
				input.Installations = []string{"api"}
			},
			expectedNodes:   []string{"installation:api upgrade runs at every up"},
			expectedWarning: "api: could not read the last value of output porter-state (run 01JFX), so the upgrade uses an older value (run 01JFA)",
		},
		{
			name: "a credential the bundle requires, given nowhere, stops the plan",
			changeInput: func(input *planner.Input) {
				input.Desired[1].MissingCredentials = []string{"api-token"}
			},
			expectedError: "api: credential api-token is required but was not provided",
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: "api",
				Inputs:       []string{"api-token"},
			},
			expectedKind: errdefs.ErrPrecondition,
		},
		{
			name: "a network as it is declared, and as the last runs found it",
			changeInput: func(input *planner.Input) {
				addNetwork(input)
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "recreating a network others are on is refused, and they are named",
			changeInput: func(input *planner.Input) {
				input.Networks = []planner.Network{
					{
						Network:    target.Network{Name: "shop_default", Hash: "sha256:4f", Internal: true},
						DeclaredBy: []string{"api"},
						Inspection: target.NetworkInspection{
							Exists:       true,
							OwnedByStack: true,
							Network:      target.Network{Hash: "sha256:4e"},
						},
						OtherUsers: []string{"blog_web of stack blog", "debug-shell"},
					},
				}
			},
			expectedError: `network shop_default: the declaration changed (internal "false", now "true"), but the network cannot be recreated because it is used by blog_web of stack blog, debug-shell`,
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "others may stay on a network that did not change",
			changeInput: func(input *planner.Input) {
				addNetwork(input).OtherUsers = []string{"debug-shell"}
				input.Installations = []string{"database"}
			},
			expectedNodes: []string{"installation:database upgrade runs at every up"},
		},
		{
			name: "a changed volume is refused, with the option that changed",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data", Hash: "sha256:4f", Options: map[string]string{"o": "size=20g"}},
						DeclaredBy: []string{"database"},
						Inspection: target.VolumeInspection{
							Exists:       true,
							OwnedByStack: true,
							Volume:       target.Volume{Hash: "sha256:4e", Options: map[string]string{"o": "size=10g"}},
						},
					},
				}
			},
			expectedError: `volume shop_data: the declaration changed (option o), but nemo never recreates a volume`,
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a volume that nemo 0.21 left has no hash: it is kept if its settings are the same",
			changeInput: func(input *planner.Input) {
				input.Desired = input.Desired[:1]
				input.Records = nil
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data", Hash: "sha256:4e", Options: map[string]string{"o": "size=10g"}},
						DeclaredBy: []string{"database"},
						Inspection: target.VolumeInspection{
							Exists:       true,
							OwnedByStack: true,
							Volume:       target.Volume{Options: map[string]string{"o": "size=10g"}},
						},
					},
				}
			},
			expectedNodes: []string{"installation:database install new"},
		},
		{
			name: "a volume that nemo 0.21 left with other settings is refused",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data", Hash: "sha256:4f", Options: map[string]string{"o": "size=20g"}},
						DeclaredBy: []string{"database"},
						Inspection: target.VolumeInspection{
							Exists:       true,
							OwnedByStack: true,
							Volume:       target.Volume{Options: map[string]string{"o": "size=10g"}},
						},
					},
				}
			},
			expectedError: `volume shop_data: the declaration changed (option o), but nemo never recreates a volume`,
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "a volume keeps its former labels, and it says so",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data", Hash: "sha256:4e", Labels: map[string]string{"backup": "daily"}},
						DeclaredBy: []string{"database"},
						Inspection: target.VolumeInspection{
							Exists:       true,
							OwnedByStack: true,
							Volume:       target.Volume{Hash: "sha256:4e"},
						},
					},
				}
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
			},
			expectedWarning: "volume shop_data: the labels changed, but the volume keeps its former ones, because Docker cannot change the labels of a volume",
		},
		{
			name: "one network declared two ways, by two installations",
			changeInput: func(input *planner.Input) {
				input.Networks = []planner.Network{
					{Network: target.Network{Name: "shop_edge", Hash: "sha256:1"}, DeclaredBy: []string{"database"}},
					{Network: target.Network{Name: "shop_edge", Hash: "sha256:2"}, DeclaredBy: []string{"api"}},
				}
			},
			expectedError: "network shop_edge: database and api declare this network with different settings",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one volume declared two ways, by two installations",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{Volume: target.Volume{Name: "shop_data", Hash: "sha256:1"}, DeclaredBy: []string{"database"}},
					{Volume: target.Volume{Name: "shop_data", Hash: "sha256:2"}, DeclaredBy: []string{"api"}},
				}
			},
			expectedError: "volume shop_data: database and api declare this volume with different settings",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one network without a name in two installations",
			changeInput: func(input *planner.Input) {
				input.Desired[0].UnnamedNetworks = []string{"shop_back"}
				input.Desired[1].UnnamedNetworks = []string{"shop_back"}
			},
			expectedError: "api: network shop_back is also declared by database",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one volume without a name in two installations",
			changeInput: func(input *planner.Input) {
				input.Desired[0].UnnamedVolumes = []string{"shop_data"}
				input.Desired[1].UnnamedVolumes = []string{"shop_data"}
			},
			expectedError: "api: volume shop_data is also declared by database",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one service key in two installations",
			changeInput: func(input *planner.Input) {
				input.Desired[1].ServiceNames = []string{"database"}
			},
			expectedError: "api: service database is also declared by database: the name of a service must be unique in a stack",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name: "one named alone, its dependency not installed",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"api"}
				delete(input.Records.Installations, "database")
			},
			expectedError: "api: parameter db-url takes an output of database, which is not installed",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "one named alone, the output of its dependency not recorded",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"api"}
				input.Desired[1].UnknownParameters = []string{"db-url"}
			},
			expectedError: "api: parameter db-url takes an output of database, but this output is not in the records",
			expectedKind:  errdefs.ErrPrecondition,
		},
		{
			name: "an external dependency that does not give the output",
			changeInput: func(input *planner.Input) {
				input.Desired[0] = planner.DesiredInstallation{Name: "database", External: true}
				delete(input.Records.Installations, "database")
				input.Desired[1].UnknownParameters = []string{"db-url"}
			},
			expectedError: "api: parameter db-url takes an output of database, which is external and does not give this output",
			expectedKind:  errdefs.ErrPrecondition,
			expectedRemedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveOutput,
				Installation: "database",
			},
		},
		{
			name: "a bundle nemo built, where gill has no side",
			changeInput: func(input *planner.Input) {
				input.InstallerSupport = planner.InstallerSupport{}
				input.Desired[1].IsBuiltByNemo = true
			},
			expectedError: "api: the bundle was built by nemo, and the installer of nemo cannot deploy to a swarm target yet",
			expectedKind:  errdefs.ErrUnsupported,
		},
		{
			name: "a bundle that drives a Docker, where there is none",
			changeInput: func(input *planner.Input) {
				input.InstallerSupport = planner.InstallerSupport{}
				input.Desired[0].IsBuiltByNemo = false
				input.Desired[1].IsBuiltByNemo = false
				input.Desired[1].IsDockerRequired = true
			},
			expectedError: "api: the bundle requires io.cnab.docker, but a swarm target has no Docker",
			expectedKind:  errdefs.ErrUnsupported,
		},
		{
			name: "what the orchestrator says it cannot express is refused",
			changeInput: func(input *planner.Input) {
				input.Volumes = []planner.Volume{
					{
						Volume:     target.Volume{Name: "shop_data"},
						DeclaredBy: []string{"database"},
						Inspection: target.VolumeInspection{
							UnsupportedError: errdefs.Errorf(errdefs.ErrUnsupported, "volume shop_data is shared, which kubernetes cannot express"),
						},
					},
				}
			},
			expectedError: "volume shop_data: volume shop_data is shared, which kubernetes cannot express",
			expectedKind:  errdefs.ErrUnsupported,
		},
		{
			name: "among dropped installations, dependants are uninstalled first",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "vendor.example.com/legacy")
				gateway := newBundleRef("vendor.example.com/legacy/gateway", "1.0.0", 'g')
				input.Records.Installations["gateway"] = newRecordedInstallation(gateway, nil, nil)
				input.Records.Installations["legacy"].Dependencies = map[string]string{"gw": "gateway"}
				input.Uninstalls["gateway"] = planner.UninstallInput{}
			},
			expectedNodes: []string{
				"installation:database upgrade runs at every up",
				"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
				"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0) after: installation:api, installation:database",
				"installation:gateway uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy/gateway 1.0.0) after: installation:api, installation:database, installation:legacy",
			},
		},
	})
}

func TestPlanUpOnChange(t *testing.T) {
	setReadyStatuses := func(input *planner.Input) {
		input.Statuses = map[string]status.Result{"database": status.NewResult(status.Report{Status: status.Ready}), "api": status.NewResult(status.Report{Status: status.Ready})}
	}
	testPlanUp(t, plan.PolicyOnChange, []planTestCase{
		{
			name:          "nothing changed and every status Ready: nothing",
			changeInput:   setReadyStatuses,
			expectedNodes: nil,
		},
		{
			name:          "a bundle that declares no status and nothing changed: nothing",
			expectedNodes: nil,
		},
		{
			name: "a Failed status plans an upgrade, with its message",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Statuses["api"] = status.NewResult(status.Report{Status: status.Failed, Message: "shop_api 0/2 running"})
			},
			expectedNodes: []string{"installation:api upgrade bundle status: Failed: shop_api 0/2 running"},
		},
		{
			name: "a value the bundle defines plans an upgrade too",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Statuses["database"] = status.NewResult(status.Report{Status: "Degraded"})
			},
			expectedNodes: []string{
				"installation:database upgrade bundle status: Degraded",
				"installation:api upgrade parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "Pending is in progress: nothing, and a warning",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Statuses["api"] = status.NewResult(status.Report{Status: status.Pending, Message: "updating"})
			},
			expectedNodes:   nil,
			expectedWarning: "api: Pending: updating",
		},
		{
			name: "a status that could not run is unknown: nothing, and a warning",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Statuses["api"] = status.NewUnknownResult("required credentials were not provided: tls-key")
			},
			expectedNodes:   nil,
			expectedWarning: "api: unknown: required credentials were not provided: tls-key",
		},
		{
			name: "a dependency bound to another installation plans an upgrade, though that one gives the same",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Desired[1].Dependencies = map[string]string{"db": "replica"}
			},
			expectedNodes: []string{"installation:api upgrade dependency db database → replica"},
		},
		{
			name: "a changed input plans an upgrade whatever the status",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
			},
			expectedNodes: []string{"installation:api upgrade parameter log-level: info → debug"},
		},
		{
			name: "what another target has is not here: a warning says it",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Target = otherTarget
				input.Records.SelectTarget(otherTarget)
			},
			expectedNodes: []string{
				"installation:database install new",
				"installation:api install new; parameter db-url known after apply after: installation:database",
			},
			expectedWarning: "shop: the stack is also installed on swarm k2x9 (api, database): only swarm p7q1 will change",
		},
		{
			name: "each up warns of each other target, with its address",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.OtherTargets = map[string]*records.TargetRecords{
					"swarm p7q1": {Installations: map[string]*records.Installation{"api": {LastAppliedRun: records.Run{Action: "install", Target: otherTarget}}}},
					"swarm z1":   {Installations: map[string]*records.Installation{"api": {LastAppliedRun: records.Run{Action: "install", Target: records.TargetID{Kind: "swarm", ID: "z1"}}}}},
				}
				input.Records.Addresses = map[string]target.Address{"swarm z1": {Host: "ssh://vm2"}}
			},
			expectedNodes:   nil,
			expectedWarning: "shop: the stack is also installed on swarm z1 at ssh://vm2 (api): only swarm k2x9 will change",
		},
		{
			name: "a stack that moves is installed here, and each up says what stays there",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Target = otherTarget
				input.PreviousTarget = thisTarget.String()
				input.Records.SelectTarget(otherTarget)
			},
			expectedNodes: []string{
				"installation:database install target changed",
				"installation:api install target changed; parameter db-url known after apply after: installation:database",
			},
			expectedWarning: "shop: the stack is also installed on swarm k2x9 (api, database): only swarm p7q1 will change\n" +
				"  After the install on the new target, the records will no longer contain what stays on the previous one. To remove it, uninstall the stack from the previous target first.",
		},
		{
			name: "a last run that did not succeed plans an upgrade",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.Installations["database"].LastAppliedRun.Status = records.Canceled
			},
			expectedNodes: []string{
				"installation:database upgrade last upgrade canceled",
				"installation:api upgrade parameter db-url known after apply after: installation:database",
			},
		},
		{
			name: "an action of the bundle's own that failed since plans nothing",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				api := input.Records.Installations["api"]
				api.Runs = append(api.Runs, records.Run{Action: "backup", Status: records.Failed, ID: "01JFY", Target: thisTarget})
			},
			expectedNodes: nil,
		},
		{
			name: "nor does it hide a changed parameter, one its action does not take",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				api := input.Records.Installations["api"]
				api.Runs = append(api.Runs, records.Run{Action: "backup", Status: records.Succeeded, ID: "01JFY", Target: thisTarget})
				input.Desired[1].ParametersApplyTo = map[string][]string{"log-level": {"install", "upgrade"}}
				input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
			},
			expectedNodes: []string{"installation:api upgrade parameter log-level: info → debug"},
		},
		{
			name: "the own outputs of an opaque bundle, given back to it, are not compared",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				b := newBundleRef("vendor.example.com/legacy", "2.3.0", 'l')
				input.Records.Installations["legacy"] = newRecordedInstallation(b, map[string]records.InputValue{"porter-state": newSecretInput("01")}, nil)
				input.Desired = append(input.Desired, planner.DesiredInstallation{Name: "legacy", Bundle: b, Parameters: map[string]records.InputValue{"porter-state": newSecretInput("02")}, OutputSources: map[string]string{"porter-state": "porter-state"}})
			},
			expectedNodes: nil,
		},
		{
			name: "a changed override plans an upgrade",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.Installations["api"].Inputs.Parameters["nemo-override"] = records.NewPlainInput("services: {}")
			},
			expectedNodes: []string{"installation:api upgrade override changed"},
		},
		{
			name: "secrets that did not change: nothing",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.Installations["api"].Inputs.Parameters["password"] = newSecretInput("01")
				input.Desired[1].Parameters["password"] = newSecretInput("01")
				input.Records.Installations["api"].Inputs.Credentials = map[string]records.InputValue{"token": {Version: "1"}}
				input.Desired[1].Credentials = map[string]records.InputValue{"token": {Version: "1"}}
			},
			expectedNodes: nil,
		},
		{
			name: "a credential only an install takes is no change once upgraded",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.Installations["api"].LastAppliedRun.Action = "install"
				input.Records.Installations["api"].Inputs.Credentials = map[string]records.InputValue{"seed": newSecretInput("01")}
				input.Desired[1].CredentialsApplyTo = map[string][]string{"seed": {"install"}}
			},
			expectedNodes: nil,
		},
		{
			name: "a parameter only an install takes is no change once upgraded",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				input.Records.Installations["api"].LastAppliedRun.Action = "install"
				input.Records.Installations["api"].Inputs.Parameters["seed"] = records.NewPlainInput("yes")
				input.Desired[1].ParametersApplyTo = map[string][]string{"seed": {"install"}}
			},
			expectedNodes: nil,
		},
		{
			name: "a network as it is declared, and as the last runs found it: nothing",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				addNetwork(input)
			},
			expectedNodes: nil,
		},
		{
			name: "a network made again upgrades who is on it",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				addChangedNetwork(input)
				input.Desired[1].DependencySources = nil
			},
			expectedNodes: []string{
				"network:shop_default recreate declaration changed",
				"installation:database upgrade network shop_default changed after: network:shop_default",
				"installation:api upgrade network shop_default changed after: installation:database, network:shop_default",
			},
		},
		{
			name: "one that a killed nemo made again since the last run of an installation upgrades that one",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				addNetwork(input)
				input.Records.Installations["api"].Inputs.ObjectIDs["network:shop_default"] = "id-0"
			},
			expectedNodes: []string{"installation:api upgrade network shop_default changed"},
		},
		{
			name: "what the manifest drops is uninstalled under every policy",
			changeInput: func(input *planner.Input) {
				setReadyStatuses(input)
				addDroppedInstallation(input, "vendor.example.com/legacy")
			},
			expectedNodes: []string{"installation:legacy uninstall removed from shop.yaml (installed bundle: vendor.example.com/legacy 2.3.0)"},
		},
	})
}

// An installation is renamed in the manifest, database becomes db, and api depends on
// it. The old one frees the name of its service first, so it does not wait for api.
func TestPlanUpRenamedDependency(t *testing.T) {
	input := newShopInput(plan.PolicyConverge)
	database := input.Desired[0]
	input.Desired[0] = planner.DesiredInstallation{
		Name:         "db",
		Bundle:       database.Bundle,
		ServiceNames: database.ServiceNames,
	}
	input.Desired[1].Dependencies = map[string]string{"db": "db"}
	input.Desired[1].DependencySources = map[string]string{"db-url": "db"}
	input.Uninstalls = map[string]planner.UninstallInput{
		"database": {ServiceNames: []string{"database"}},
	}

	madePlan, err := planner.PlanUp(input)
	if err != nil {
		t.Fatal(err)
	}

	nodes := plantest.FormatNodes(madePlan)
	expectedPrefixes := []string{
		"installation:database uninstall",
		"installation:db install",
		"installation:api upgrade",
	}
	for i, expectedPrefix := range expectedPrefixes {
		if i >= len(nodes) || !strings.HasPrefix(nodes[i], expectedPrefix) {
			t.Fatalf("expected nodes %q in order, got %q", expectedPrefixes, nodes)
		}
	}
}

// A plan carries what its apply compares: the serial, the pins and the statuses that
// it was made from.
func TestPlanUpContent(t *testing.T) {
	input := newShopInput(plan.PolicyOnChange)
	input.Statuses["database"] = status.NewResult(status.Report{Status: status.Ready})
	input.ForceRecreate = []string{"api"}
	input.Desired[0].Parameters = map[string]records.InputValue{
		"nemo-override": records.NewPlainInput("services: {}"),
	}
	addChangedNetwork(&input)

	madePlan, err := planner.PlanUp(input)
	if err != nil {
		t.Fatal(err)
	}

	if madePlan.Serial != 43 {
		t.Errorf("expected serial 43, got %d", madePlan.Serial)
	}
	if madePlan.Pins["api"].BundleDigest != newDigest('a') {
		t.Errorf("expected the bundle of api to be pinned, got %v", madePlan.Pins)
	}
	if madePlan.Statuses["database"].State != status.Ready {
		t.Errorf("expected the status of database, got %v", madePlan.Statuses)
	}
	expectedForceRecreate := map[string]bool{
		"installation:api":      true,
		"installation:database": false,
		"network:shop_default":  false,
	}
	for nodeID, isForced := range expectedForceRecreate {
		node, isPlanned := madePlan.Node(nodeID)
		if !isPlanned || node.ForceRecreate != isForced {
			t.Errorf("%s: expected ForceRecreate %t, got %+v", nodeID, isForced, node)
		}
	}
}

// An up says what stays on another target only if it is about it.
func TestPlanUpOtherTargetNotRequested(t *testing.T) {
	input := newShopInput(plan.PolicyOnChange)
	input.Records.Installations["database"].LastAppliedRun.Target = otherTarget
	input.Records.SelectTarget(thisTarget)
	input.Installations = []string{"api"}
	input.PreviousTarget = otherTarget.String()

	madePlan, err := planner.PlanUp(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(madePlan.Warnings) > 0 {
		t.Errorf("expected no warning, got %v", madePlan.Warnings)
	}
}

// The plan shows what it creates, with every setting.
func TestPlanUpCreatedObjects(t *testing.T) {
	input := newShopInput(plan.PolicyConverge)
	network := target.Network{
		Name:       "shop_edge",
		Hash:       "sha256:1",
		Driver:     "bridge",
		Internal:   true,
		Attachable: true,
		EnableIPv4: new(true),
		EnableIPv6: new(true),
		IPAM:       target.IPAM{Driver: "default"},
		Options:    map[string]string{"mtu": "1400"},
		Labels:     map[string]string{"team": "shop"},
	}
	volume := target.Volume{
		Name:    "shop_data",
		Hash:    "sha256:2",
		Driver:  "nfs",
		Options: map[string]string{"share": "a"},
		Labels:  map[string]string{"backup": "daily"},
	}
	input.Networks = []planner.Network{{Network: network, DeclaredBy: []string{"api"}}}
	input.Volumes = []planner.Volume{{Volume: volume, DeclaredBy: []string{"api"}}}

	madePlan, err := planner.PlanUp(input)
	if err != nil {
		t.Fatal(err)
	}

	expectedObjects := map[string]plan.Object{
		"network:shop_edge": {
			Kind:       plan.KindNetwork,
			Name:       network.Name,
			Hash:       network.Hash,
			Driver:     network.Driver,
			Internal:   network.Internal,
			Attachable: network.Attachable,
			EnableIPv4: network.EnableIPv4,
			EnableIPv6: network.EnableIPv6,
			IPAM:       network.IPAM,
			Options:    network.Options,
			Labels:     network.Labels,
			DeclaredBy: []string{"api"},
		},
		"volume:shop_data": {
			Kind:       plan.KindVolume,
			Name:       volume.Name,
			Hash:       volume.Hash,
			Driver:     volume.Driver,
			Options:    volume.Options,
			Labels:     volume.Labels,
			DeclaredBy: []string{"api"},
		},
	}
	for _, node := range madePlan.Nodes {
		expectedObject, isExpected := expectedObjects[node.ID]
		if !isExpected {
			continue
		}
		delete(expectedObjects, node.ID)
		if !reflect.DeepEqual(*node.Object, expectedObject) {
			t.Errorf("expected %s to be\n%+v\ngot\n%+v", node.ID, expectedObject, *node.Object)
		}
	}
	if len(expectedObjects) > 0 {
		t.Errorf("expected a plan that also creates %v", expectedObjects)
	}
}

// Images are sent in the order of the nodes. Those of database come before those of cache,
// because api waits for database and nothing waits for cache.
func TestPlanUpOrdersImagesByLongestChain(t *testing.T) {
	input := newShopInput(plan.PolicyConverge)
	input.Records = nil
	input.Desired = append(input.Desired, planner.DesiredInstallation{
		Name:   "cache",
		Bundle: newBundleRef("registry.example.com/shop/cache", "7.4.0", 'c'),
	})
	for i := range input.Desired {
		installation := &input.Desired[i]
		installation.MissingImages = []string{"gill:1", "shop/" + installation.Name + ":1"}
	}

	madePlan, err := planner.PlanUp(input)
	if err != nil {
		t.Fatal(err)
	}

	var orderedImages []string
	for _, node := range madePlan.Nodes {
		if node.Action == plan.ActionLoad {
			orderedImages = append(orderedImages, node.Name)
		}
	}
	expectedImages := []string{"gill:1", "shop/database:1", "shop/cache:1", "shop/api:1"}
	if !slices.Equal(orderedImages, expectedImages) {
		t.Errorf("expected the images in the order %v, got %v", expectedImages, orderedImages)
	}
}
