// Package nemo is nemo's API. The nemo CLI and the Terraform provider are
// its clients: they turn their inputs into requests, and render the results.
// Nothing here prints.
package nemo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/cnabio/cnab-go/valuesource"
	"github.com/cnabio/cnab-to-oci/relocation"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/credentials"
	"github.com/sntns/nemo/pkg/progress"
	"github.com/sntns/nemo/pkg/runtime"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
	"github.com/sntns/nemo/pkg/storage/file"
	"github.com/sntns/nemo/pkg/target"
)

// Options configure nemo.
type Options struct {
	// Home is where nemo keeps its files. Empty, it is $NEMO_HOME, or ~/.nemo.
	Home string
	// Owner is the tool nemo acts for, terraform for its provider: it
	// manages the stacks whose records it writes on their target, and
	// another nemo refuses to write them.
	Owner string
	// Force writes a stack another tool manages anyway.
	Force bool
}

// Nemo is the entry point of the API.
type Nemo struct {
	// store keeps the records of the stacks that keep them at home; the
	// others are on their target, opened for the time of an operation.
	store     storage.Store
	manifests *stack.Store
	owner     string
	force     bool
	mutex     sync.Mutex
	opened    map[string]*session

	execute func(context.Context, runtime.Request) (runtime.Run, error)
	// openTarget opens the records a stack keeps on its target.
	openTarget func(context.Context, stack.Stack, bool) (targetRecords, error)
	// load reads a bundle from its source.
	load func(context.Context, string) (cnab.BundleReference, error)
	// tags lists the versions of a bundle in its registry.
	tags cnab.TagLister
}

// New returns the API.
func New(opts Options) (*Nemo, error) {
	home := opts.Home
	if home == "" {
		var err error
		if home, err = file.DefaultRoot(); err != nil {
			return nil, err
		}
	}
	return &Nemo{
		store: file.New(home), manifests: stack.NewStore(home), owner: opts.Owner, force: opts.Force,
		execute: runtime.Execute, openTarget: openTarget, load: LoadBundle, tags: bundle.RegistryTags{},
	}, nil
}

// ActionRequest is an action on one installation of a bundle. What it
// leaves out comes from the installation, when nemo knows it.
type ActionRequest struct {
	// InstallationSpec names the installation and its stack; its name can
	// be left out when BundleSource is given. Its parameters and
	// credentials override the installation's, and its bundle reference is
	// recorded with it.
	storage.InstallationSpec
	// BundleSource is the bundle to run: a bundle.json, or where it was
	// pushed, docker://REFERENCE or oci:PATH. Install needs it; upgrade and
	// uninstall take the installation's when it is left out.
	BundleSource string
	// Target receives the deployment. Left empty, it is the installation's;
	// it can't change once installed.
	Target target.Target
	// Installer says where the invocation image runs. Left empty, it is the
	// installation's.
	Installer target.Installer
	// Progress receives the events of the action.
	Progress progress.Sink
	// Validate runs the bundle's validate action instead, with what the
	// action would run with: nothing changes, and nothing is recorded.
	Validate bool
	// ReplaceParameters makes the request's parameters all the
	// installation's: one it leaves out goes back to the bundle's default,
	// instead of keeping its recorded value. A stack's actions set it.
	ReplaceParameters bool
}

// Run is the record of an action: what was asked, and what came of it.
// Values of sensitive parameters and outputs are redacted, and credentials
// appear by name only.
type Run struct {
	Installation string            `json:"installation"`
	Revision     string            `json:"revision"`
	Action       string            `json:"action"`
	Bundle       BundleVersion     `json:"bundle"`
	Target       target.Target     `json:"target"`
	Driver       string            `json:"driver"`
	Parameters   map[string]any    `json:"parameters,omitempty"`
	Credentials  []string          `json:"credentials,omitempty"`
	Status       string            `json:"status"`
	Started      time.Time         `json:"started"`
	Ended        time.Time         `json:"ended"`
	Outputs      map[string]string `json:"outputs,omitempty"`
}

// BundleVersion identifies a bundle, by its name and version.
type BundleVersion struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Redacted replaces the value of a sensitive parameter or output, and of a
// value source.
const Redacted = credentials.Redacted

// Install installs the bundle. Installing again an installed bundle applies
// it again, as an upgrade does.
func (nemo *Nemo) Install(ctx context.Context, request ActionRequest) (Run, error) {
	return nemo.act(ctx, cnab.ActionInstall, request, nil)
}

// Upgrade upgrades an installation, to the bundle given or to its own.
func (nemo *Nemo) Upgrade(ctx context.Context, request ActionRequest) (Run, error) {
	return nemo.act(ctx, cnab.ActionUpgrade, request, nil)
}

// Uninstall removes an installation.
func (nemo *Nemo) Uninstall(ctx context.Context, request ActionRequest) (Run, error) {
	return nemo.act(ctx, cnab.ActionUninstall, request, nil)
}

// act runs an action, on the bundle loaded from the request's source unless
// it is given loaded. When it ran and failed, both the Run and the error
// are returned. Every action that ran is recorded, and so is the
// installation's new state.
func (nemo *Nemo) act(ctx context.Context, action string, request ActionRequest, loaded *cnab.BundleReference) (_ Run, err error) {
	closeRecords, err := nemo.open(ctx, nil, request.Stack, true)
	if err != nil {
		return Run{}, err
	}
	defer release(closeRecords, &err)
	plan, err := nemo.plan(ctx, action, request, loaded)
	if err != nil {
		return Run{}, err
	}
	return nemo.perform(ctx, action, request, plan)
}

// perform runs the planned action, telling its installation's progress.
func (nemo *Nemo) perform(ctx context.Context, action string, request ActionRequest, plan actionPlan) (Run, error) {
	events := progress.About(progressOf(request.Progress), plan.stack+"/"+plan.bundle.Name)
	working, done := progress.Event{Group: progress.Installation, State: progress.Working, Message: action}, progress.Event{Group: progress.Installation, State: progress.Done, Message: action}
	if request.Validate {
		working.Message, done.State = cnab.ActionValidate, progress.Pending
	}
	events.Emit(working)
	run, err := nemo.run(ctx, action, request, plan, events)
	if err != nil {
		// The installation and its action are the event's already: a failed run says only how it ended.
		message := err.Error()
		var failed *runtime.FailedError
		if errors.As(err, &failed) {
			message = failed.Cause
		}
		events.Emit(progress.Event{Group: progress.Installation, State: progress.Error, Message: message})
	} else {
		events.Emit(done)
	}
	return run, err
}

// progressOf is the sink of a request, which may give none.
func progressOf(sink progress.Sink) progress.Sink {
	if sink == nil {
		return progress.Discard
	}
	return sink
}

// run runs the planned action and records it.
func (nemo *Nemo) run(ctx context.Context, action string, request ActionRequest, plan actionPlan, events progress.Sink) (Run, error) {
	if request.Validate {
		if _, declared := plan.bundle.Actions[cnab.ActionValidate]; !declared {
			return Run{}, fmt.Errorf("the bundle %s has no %s action: it was built by an older nemo", plan.bundle.Name, cnab.ActionValidate)
		}
		action = cnab.ActionValidate
	}
	if err := plan.readCredentials(action); err != nil {
		return Run{}, err
	}
	run, err := nemo.execute(ctx, runtime.Request{
		Bundle:      plan.bundle,
		Stack:       request.Stack,
		Action:      action,
		Target:      nemo.reach(request.Stack, plan.target),
		Installer:   plan.installer,
		Parameters:  plan.parameters,
		Credentials: plan.values,
		Relocation:  plan.relocation,
		Recorded:    plan.recorded,
		Source:      plan.source,
		Custom:      storage.RunCustom{Target: recordedTarget(plan.target), Installer: plan.installer, Credentials: credentials.Recorded(plan.credentials), RelocationMap: plan.relocation},
		Progress:    events,
	})
	if run.Claim.ID == "" || request.Validate {
		return Run{}, err
	}

	run = redact(plan.bundle, run)
	// Recorded even when ctx ends: a target's records are written through its Docker.
	if saveErr := nemo.save(context.WithoutCancel(ctx), plan, run); saveErr != nil {
		err = errors.Join(err, fmt.Errorf("the action ran, but could not be recorded: %w", saveErr))
	}
	return Run{
		Installation: run.Claim.Installation,
		Revision:     run.Claim.Revision,
		Action:       run.Claim.Action,
		Bundle:       BundleVersion{Name: plan.bundle.Name, Version: plan.bundle.Version},
		Target:       recordedTarget(plan.target),
		Driver:       plan.installer.DriverName(),
		Parameters:   run.Claim.Parameters,
		Credentials:  plan.given,
		Status:       run.Result.Status,
		Started:      run.Claim.Created,
		Ended:        run.Result.Created,
		Outputs:      run.Outputs,
	}, err
}

// actionPlan is what an action runs with: the request, completed by the installation.
type actionPlan struct {
	stack       string
	bundle      cnab.ExtendedBundle
	reference   storage.BundleReference
	target      target.Target
	installer   target.Installer
	parameters  map[string]string
	credentials []valuesource.Strategy
	relocation  relocation.ImageRelocationMap
	source      string
	digest      string
	// recorded says the bundle was read back from the records on the
	// stack's target.
	recorded bool
	// values are the credentials read from their sources, packed for the
	// installer, and given their names, once read.
	values valuesource.Set
	given  []string
	read   bool
}

// readCredentials reads the credentials of the action from their sources,
// unless they were read already: a stack reads them all before it acts.
func (plan *actionPlan) readCredentials(action string) error {
	if plan.read {
		return nil
	}
	override := plan.parameters[cnab.ParameterOverride]
	if _, declared := plan.bundle.Parameters[cnab.ParameterOverride]; override != "" && !declared {
		return fmt.Errorf("the bundle %s was built by a nemo that can't take an override: build it again", plan.bundle.Name)
	}
	extended, err := credentials.WithOverride(plan.bundle, override)
	if err != nil {
		return err
	}
	values, err := credentials.Resolve(plan.credentials, extended, action)
	if err != nil {
		return err
	}
	plan.given = slices.Sorted(maps.Keys(values))
	if plan.values, err = credentials.Pack(plan.bundle, extended, values); err != nil {
		return err
	}
	plan.read = true
	return nil
}

// plan is what an action runs: its bundle, the request's, else the one of
// the installation nemo keeps, and its target, installer, parameters and
// credentials, from the request, and from the installation unless it is a
// fresh install.
func (nemo *Nemo) plan(ctx context.Context, action string, request ActionRequest, loaded *cnab.BundleReference) (actionPlan, error) {
	plan := actionPlan{stack: request.Stack}
	given, err := nemo.givenBundle(ctx, request, loaded)
	if err != nil {
		return plan, err
	}
	name := request.Name
	if name == "" && given != nil {
		name = given.Definition.Name
	}
	if request.Stack == "" || name == "" {
		return plan, errors.New("give the stack, and the bundle's name or its file")
	}

	stored, err := nemo.records(request.Stack).GetInstallation(ctx, request.Stack, name)
	known := err == nil
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return plan, err
	}
	installed := known && stored.IsInstalled()
	manifest, onTarget := nemo.sessionOf(request.Stack)
	if given == nil && action != cnab.ActionInstall && known && onTarget && manifest != nil {
		var unused string
		given, request.BundleSource, request.Bundle, unused = nemo.copyOf(ctx, *manifest, stored)
		if unused != "" {
			progress.About(progressOf(request.Progress), request.Stack+"/"+name).Emit(progress.Event{Group: progress.Installation, State: progress.Warning, Message: "runs the bundle the records on the target keep: " + unused})
		}
	}
	if err := allowed(action, request.Stack+"/"+name, given != nil, known, installed); err != nil {
		return plan, err
	}

	if given != nil {
		plan.bundle, plan.relocation, plan.source, plan.digest = given.Definition, given.RelocationMap, request.BundleSource, given.Digest.String()
		plan.reference = cmp.Or(request.Bundle, referenceOf(request.BundleSource, plan.bundle.Version))
	} else {
		if plan.bundle, err = nemo.bundleOf(ctx, stored); err != nil {
			return plan, err
		}
		plan.reference, plan.relocation, plan.source, plan.digest = stored.Bundle, stored.RelocationMap, stored.Status.BundleReference, stored.Status.BundleDigest
	}

	plan.target, plan.installer, plan.parameters = request.Target, request.Installer, maps.Clone(request.Parameters)
	plan.recorded = given == nil && onTarget
	if manifest != nil {
		if plan.target, err = itsTarget(*manifest, request.Target); err != nil {
			return plan, err
		}
		if request.Installer.Driver == "" && request.Installer.Kubernetes == nil {
			plan.installer = manifest.Installer
		}
		if _, override := plan.parameters[cnab.ParameterOverride]; !override {
			if spec := specOf(*manifest, name); spec != nil && spec.Override != "" {
				if plan.parameters == nil {
					plan.parameters = map[string]string{}
				}
				plan.parameters[cnab.ParameterOverride] = spec.Override
			}
		}
	}
	var recorded []valuesource.Strategy
	if known && (installed || action != cnab.ActionInstall) {
		if err := plan.goOnFrom(stored, request, manifest != nil, onTarget); err != nil {
			return plan, err
		}
		recorded = stored.Credentials
	}
	extended, err := credentials.WithOverride(plan.bundle, plan.parameters[cnab.ParameterOverride])
	if err != nil {
		return plan, err
	}
	// A bundle read back from the records on the target names the credentials it would read: it gets the command's alone.
	if !plan.recorded {
		recorded = credentials.Merge(extended, recorded, nemo.manifestCredentials(request.Stack, plan.bundle))
	}
	plan.credentials = credentials.Merge(extended, recorded, request.Credentials)
	return plan, nemo.sourceParameters(ctx, &plan, action, name)
}

// copyOf returns the bundle the manifest gives the installation, its source
// and its reference, when it is the one installed, by its digest, else by
// its version: nemo runs its own copy rather than the one the records on
// the target keep. Else it says why not, when the manifest names one.
func (nemo *Nemo) copyOf(ctx context.Context, manifest stack.Stack, stored storage.Installation) (*cnab.BundleReference, string, storage.BundleReference, string) {
	spec := specOf(manifest, stored.Name)
	if spec == nil || spec.External != nil {
		return nil, "", storage.BundleReference{}, ""
	}
	source, err := manifest.Source(*spec)
	switch {
	case err != nil:
		return nil, "", storage.BundleReference{}, err.Error()
	case source == "":
		return nil, "", storage.BundleReference{}, ""
	}
	loaded, err := nemo.load(ctx, source)
	switch {
	case err != nil:
		return nil, "", storage.BundleReference{}, err.Error()
	case loaded.Definition.Name != stored.Name || loaded.Digest.String() != stored.Status.BundleDigest || stored.Status.BundleDigest == "" && loaded.Definition.Version != stored.Status.BundleVersion:
		return nil, "", storage.BundleReference{}, fmt.Sprintf("the manifest gives %s %s, not the one installed", loaded.Definition.Name, loaded.Definition.Version)
	}
	return &loaded, source, spec.Bundle, ""
}

// specOf is the installation the manifest lists by that name, if any.
func specOf(manifest stack.Stack, name string) *storage.InstallationSpec {
	index := slices.IndexFunc(manifest.Installations, func(spec storage.InstallationSpec) bool { return spec.Name == name })
	if index < 0 {
		return nil
	}
	return &manifest.Installations[index]
}

// sourceParameters gives each parameter the bundle reads from an output, and
// the action is not given, the output of the last run that has it: of the
// installation, or of the installation of a dependency of the bundle in the
// stack. A sensitive output is not recorded: nemo up works it out instead.
func (nemo *Nemo) sourceParameters(ctx context.Context, plan *actionPlan, action, name string) error {
	if plan.bundle.ParameterSources == nil {
		return nil
	}
	results := map[string][]cnab.Result{}
	for parameter, source := range *plan.bundle.ParameterSources {
		declaration, declared := plan.bundle.Parameters[parameter]
		if _, given := plan.parameters[parameter]; given || !declared || !declaration.AppliesTo(action) {
			continue
		}
		installation, output, ok := name, "", false
		if output, ok = source.Output(); !ok {
			var key string
			if key, output, ok = source.DependencyOutput(); ok && plan.bundle.Dependencies != nil {
				var err error
				if installation, err = plan.bundle.Dependencies.Requires[key].BundleName(); err != nil {
					return fmt.Errorf("parameter %s: dependency %s: %w", parameter, key, err)
				}
			}
		}
		if !ok {
			continue
		}
		value, found, err := nemo.lastOutput(ctx, plan.stack, installation, output, results)
		if err != nil {
			return err
		}
		if found {
			if plan.parameters == nil {
				plan.parameters = map[string]string{}
			}
			plan.parameters[parameter] = value
		}
	}
	return nil
}

// lastOutput is the output of the installation's last run that recorded it,
// its results read once into results.
func (nemo *Nemo) lastOutput(ctx context.Context, stack, installation, output string, results map[string][]cnab.Result) (string, bool, error) {
	records := nemo.records(stack)
	listed, read := results[installation]
	if !read {
		var err error
		if listed, err = records.ListResults(ctx, stack, installation); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return "", false, err
		}
		results[installation] = listed
	}
	for _, result := range slices.Backward(listed) {
		outputs, err := records.GetOutputs(ctx, stack, installation, result.ID)
		if err != nil {
			return "", false, err
		}
		if value, ok := outputs[output]; ok && value != Redacted {
			return value, true, nil
		}
	}
	return "", false, nil
}

// givenBundle is the request's bundle: the one loaded already, else the one
// at its source, or nil without either. It must be the installation's.
func (nemo *Nemo) givenBundle(ctx context.Context, request ActionRequest, loaded *cnab.BundleReference) (*cnab.BundleReference, error) {
	if loaded == nil && request.BundleSource != "" {
		reference, err := nemo.load(ctx, request.BundleSource)
		if err != nil {
			return nil, err
		}
		loaded = &reference
	}
	if loaded != nil && request.Name != "" && request.Name != loaded.Definition.Name {
		return nil, fmt.Errorf("the bundle at %s is %s, not %s", request.BundleSource, loaded.Definition.Name, request.Name)
	}
	return loaded, nil
}

// allowed tells whether the action can run on the installation: an install
// needs a bundle, an upgrade an installation, and an installation nemo does
// not know needs its bundle.
func allowed(action, installation string, hasBundle, known, installed bool) error {
	switch {
	case action == cnab.ActionInstall && !hasBundle:
		return errors.New("install needs the bundle's source")
	case action == cnab.ActionUpgrade && !installed:
		return fmt.Errorf("%s is not installed", installation)
	case !known && !hasBundle:
		return fmt.Errorf("nemo does not know %s: give its bundle's source and its target", installation)
	}
	return nil
}

// goOnFrom takes from the installation what the request leaves: its
// parameters, under the request's; and, of a stack nemo has no manifest of,
// its target, which must stay, and its installer unless one is given. A
// stack nemo has the manifest of is where the manifest says, which an
// installation recorded at home must be already; the records a stack keeps
// on its target say nothing of where it is.
func (plan *actionPlan) goOnFrom(stored storage.Installation, request ActionRequest, manifest, onTarget bool) error {
	switch {
	case onTarget:
	case manifest:
		if err := stays(stored, plan.target); err != nil {
			return err
		}
	default:
		var err error
		if plan.target, err = sameTarget(stored, request.Target); err != nil {
			return err
		}
		if request.Installer.Driver == "" && request.Installer.Kubernetes == nil {
			plan.installer = stored.Installer
		}
	}
	if !request.ReplaceParameters {
		kept := stored.Parameters
		if manifest {
			// What the bundle's override declares, nemo reads as credentials: the manifest gives it, or none.
			kept = maps.Clone(kept)
			delete(kept, cnab.ParameterOverride)
		}
		plan.parameters = declared(plan.bundle.Parameters, kept, plan.parameters)
	}
	return nil
}

// bundleOf returns the bundle the installation's last action ran, from its
// claim, where Porter keeps it too.
func (nemo *Nemo) bundleOf(ctx context.Context, installation storage.Installation) (cnab.ExtendedBundle, error) {
	run, err := nemo.records(installation.Stack).GetRun(ctx, installation.Stack, installation.Name, installation.Status.RunID)
	if err != nil {
		return cnab.ExtendedBundle{}, fmt.Errorf("the bundle of %s: %w", installation.ID(), err)
	}
	bundle, err := cnab.NewBundle(run.Bundle)
	if err != nil {
		return cnab.ExtendedBundle{}, fmt.Errorf("the bundle of %s: %w", installation.ID(), err)
	}
	return bundle, nil
}

// referenceOf is the reference of a bundle given by its source, as Porter
// writes it: the repository and tag of a registry, or the bundle.json. A
// layout is no repository: the installation's status says where it is.
func referenceOf(source, version string) storage.BundleReference {
	location, err := bundle.ParseLocation(source)
	switch {
	case err != nil:
		return storage.BundleReference{File: source}
	case location.Transport == bundle.Registry:
		if reference, err := cnab.ParseOCIReference(location.Reference); err == nil && reference.HasTag() {
			return storage.BundleReference{Repository: reference.Repository(), Version: reference.Tag()}
		}
	}
	return storage.BundleReference{Version: version}
}

// LoadBundle reads a bundle from a bundle.json, or pulls it from where it was pushed.
func LoadBundle(ctx context.Context, source string) (cnab.BundleReference, error) {
	if location, err := bundle.ParseLocation(source); err == nil {
		return bundle.Pull(ctx, location)
	}
	extended, err := cnab.LoadBundle(source)
	return cnab.BundleReference{Definition: extended}, err
}

// recordedTarget is the target as nemo records it: its TLS given by value
// without its value.
func recordedTarget(deployment target.Target) target.Target {
	if tls := deployment.TLS; tls != nil {
		deployment.TLS = &target.TLS{CA: credentials.RecordedSource(tls.CA), Cert: credentials.RecordedSource(tls.Cert), Key: credentials.RecordedSource(tls.Key)}
	}
	return deployment
}

// sameTarget returns the installation's target, completed by the one
// given, which can only repeat it: an installation is not moved. Its volume
// types can change, the volumes that exist kept as they are, and so can how
// its images reach it.
func sameTarget(stored storage.Installation, given target.Target) (target.Target, error) {
	deployment := stored.Target
	if given.Host != "" || given.Context != "" {
		deployment.Host, deployment.Context = given.Host, given.Context
	}
	deployment.Orchestrator = cmp.Or(given.Orchestrator, deployment.Orchestrator)
	if err := stays(stored, deployment); err != nil {
		return stored.Target, err
	}
	if given.Volumes != nil {
		deployment.Volumes = given.Volumes
	}
	deployment.Images = cmp.Or(given.Images, deployment.Images)
	return deployment, nil
}

// stays checks that the installation is deployed on the target, with its
// orchestrator: an installation is not moved.
func stays(stored storage.Installation, deployment target.Target) error {
	if stored.Target.Host != deployment.Host || stored.Target.Context != deployment.Context {
		return fmt.Errorf("%s is deployed on %s: uninstall it there first", stored.ID(), placeOf(stored.Target))
	}
	if stored.Target.Orchestrator != deployment.Orchestrator {
		return fmt.Errorf("%s is deployed with %s: uninstall it with %s first", stored.ID(), stored.Target.Orchestrator, stored.Target.Orchestrator)
	}
	return nil
}

// itsTarget is the target of an action on a stack nemo has the manifest
// of: the manifest's, which a target given can only repeat.
func itsTarget(manifest stack.Stack, given target.Target) (target.Target, error) {
	deployment := manifest.Target
	if (given.Host != "" || given.Context != "") && (given.Host != deployment.Host || given.Context != deployment.Context) {
		return deployment, fmt.Errorf("stack %s is on %s, not %s", manifest.Name, placeOf(deployment), placeOf(given))
	}
	if given.Orchestrator != "" && given.Orchestrator != deployment.Orchestrator {
		return deployment, fmt.Errorf("stack %s runs on %s, not %s", manifest.Name, deployment.Orchestrator, given.Orchestrator)
	}
	if given.Images != "" && given.Images != deployment.Images || given.Volumes != nil && !reflect.DeepEqual(given.Volumes, deployment.Volumes) {
		return deployment, fmt.Errorf("stack %s takes how images reach its target, and its volume types, from its manifest", manifest.Name)
	}
	return deployment, nil
}

// placeOf names where a target is.
func placeOf(deployment target.Target) string {
	switch {
	case deployment.Host != "":
		return deployment.Host
	case deployment.Context != "":
		return "the docker context " + deployment.Context
	}
	return "the environment's Docker"
}

// declared returns the stored values the bundle still declares, overridden
// by the values given.
func declared[V, D any](declarations map[string]D, stored, given map[string]V) map[string]V {
	result := map[string]V{}
	for name, value := range stored {
		if _, ok := declarations[name]; ok {
			result[name] = value
		}
	}
	maps.Copy(result, given)
	return result
}

// redact returns the run with the values of its sensitive parameters and
// outputs replaced: what is recorded or returned never holds them.
func redact(bundle cnab.ExtendedBundle, run runtime.Run) runtime.Run {
	parameters := map[string]any{}
	for name, value := range run.Claim.Parameters {
		if bundle.IsSensitiveParameter(name) {
			value = Redacted
		}
		parameters[name] = value
	}
	run.Claim.Parameters = parameters

	outputs := map[string]string{}
	for name, value := range run.Outputs {
		if output, ok := bundle.Outputs[name]; ok {
			if definition, ok := bundle.Definitions[output.Definition]; ok && definition.WriteOnly != nil && *definition.WriteOnly {
				value = Redacted
			}
		}
		outputs[name] = value
	}
	run.Outputs = outputs
	return run
}

// save records the run and its result, redacted, then the installation as
// the run left it, as Porter sums it up. Nothing secret is written:
// credentials are kept by source only.
func (nemo *Nemo) save(ctx context.Context, plan actionPlan, run runtime.Run) error {
	bundle, claim, result := plan.bundle, run.Claim, run.Result
	records := nemo.records(plan.stack)
	if err := records.SaveRun(ctx, plan.stack, bundle.Name, claim); err != nil {
		return err
	}
	if err := records.SaveResult(ctx, plan.stack, bundle.Name, result, run.Outputs); err != nil {
		return err
	}

	stored, err := records.GetInstallation(ctx, plan.stack, bundle.Name)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	status := stored.Status
	if status.Created.IsZero() {
		status.Created = claim.Created
	}
	status.RunID, status.Action, status.ResultID, status.ResultStatus, status.Modified = claim.ID, claim.Action, result.ID, result.Status, result.Created
	status.BundleReference, status.BundleVersion, status.BundleDigest = plan.source, bundle.Version, plan.digest
	// What the project declares, rendered as its installer did: nil for a bundle nemo can't read.
	declared, _ := inventoryOf(ctx, runtime.Request{Bundle: bundle, Stack: plan.stack, Action: claim.Action, Target: nemo.reach(plan.stack, plan.target), Parameters: plan.parameters}, plan.values)
	if result.Status == cnab.StatusSucceeded {
		switch claim.Action {
		case cnab.ActionInstall, cnab.ActionUpgrade:
			if status.Installed == nil || status.Uninstalled != nil {
				status.Installed = &result.Created
			}
			status.Uninstalled = nil
			status.Objects = objectsOf(declared, status.Objects)
		case cnab.ActionUninstall:
			status.Uninstalled = &result.Created
			status.Objects = nil
		}
	}
	object := stored.Object
	if key, shared := sharedOf(bundle, declared); shared && object == nil {
		object = &storage.Object{Kind: kindOf(key.group), Name: key.name}
	}

	parameters := map[string]string{}
	for name, value := range plan.parameters {
		// A sourced parameter is read again from its output at each action.
		if name != cnab.ParameterOrchestrator && !bundle.IsSensitiveParameter(name) && !bundle.IsSourced(name) {
			parameters[name] = value
		}
	}
	return records.SaveInstallation(ctx, storage.Installation{
		InstallationSpec: storage.InstallationSpec{
			Name:        bundle.Name,
			Stack:       plan.stack,
			Bundle:      plan.reference,
			Parameters:  parameters,
			Credentials: credentials.Recorded(plan.credentials),
		},
		Target:        recordedTarget(plan.target),
		Installer:     plan.installer,
		RelocationMap: plan.relocation,
		Object:        object,
		Status:        status,
	})
}
