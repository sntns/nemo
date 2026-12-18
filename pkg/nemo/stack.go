package nemo

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cnabio/cnab-go/valuesource"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/credentials"
	"github.com/sntns/nemo/pkg/progress"
	"github.com/sntns/nemo/pkg/runtime"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
)

// UpRequest brings a stack to its file.
type UpRequest struct {
	Stack stack.Stack
	// Only names the installations to act on, with their dependencies not
	// installed yet; empty, all of the stack's.
	// Up then leaves alone the others, and what the stack no longer has.
	Only []string
	// Purge also removes the volumes and the images of the bundles the stack no longer has.
	Purge bool
	// Progress receives the events of the actions: first each installation
	// pending, then what each action does.
	Progress progress.Sink
}

// DownRequest removes a stack, by its name.
type DownRequest struct {
	Name string
	// Manifest is the stack's, when nemo does not keep it: it says where
	// the records of its installations are.
	Manifest *stack.Stack
	// Purge also removes the volumes and the images.
	Purge    bool
	Progress progress.Sink
}

// StackResult is the runs of an up or a down, in the order they ran.
type StackResult struct {
	Runs []Run `json:"runs"`
}

// StackPlan is what an up would leave of a stack.
type StackPlan struct {
	// Objects are the networks, volumes, configs and secrets its
	// installations will declare on the target, by kind then name, each with
	// those that use it: as storage.Objects lists them from the records the
	// up writes once its actions succeeded.
	Objects []storage.ObjectUse `json:"objects"`
}

// Up brings the stack to its manifest. It plans before it touches anything:
// it reads every installation's credentials, renders its compose project to
// know what it declares on the target, and refuses what two installations
// can't share. An object two installations share gets an installation of
// its own, which creates it alone, with no service: its users depend on it.
// Up then checks every bundle that has a validate action, installs the
// bundles not installed and upgrades the others, and uninstalls the
// installations the stack no longer has. Each starts as soon as those it
// depends on are done, beside the others that can; on the way down,
// dependants first, and a shared object after its users. After an action
// fails it starts no other, and waits for those under way.
func (nemo *Nemo) Up(ctx context.Context, request UpRequest) (_ StackResult, err error) {
	events := progressOf(request.Progress)
	planning(events, request.Stack.Name, "opening the records", 0, 0)
	done, err := nemo.open(ctx, &request.Stack, request.Stack.Name, true)
	if err != nil {
		return StackResult{}, err
	}
	defer release(done, &err)
	plan, err := nemo.planUp(ctx, request, events)
	if err != nil {
		return StackResult{}, err
	}
	warnings, err := nemo.prepare(ctx, plan, events)
	if err != nil {
		return StackResult{}, err
	}
	planned(events, plan.stack.Name)
	announceShared(events, plan.stack.Name, plan.shared)
	plan.announce(events)
	for _, warning := range warnings {
		events.Emit(warning)
	}
	for _, shared := range plan.shared {
		if _, acts := plan.nodes[shared.node()]; !acts {
			events.Emit(progress.Event{Installation: plan.stack.Name, Group: shared.group, Item: shared.name, State: progress.Done})
		}
	}

	var checks []step
	for _, bundle := range plan.validated() {
		checks = append(checks, step{name: bundle.Name})
	}
	err = schedule(checks, plan.limit, func(current step) error {
		_, err := nemo.actOn(ctx, plan, plan.entries[current.name].loaded.Definition, events, true)
		return err
	})
	if err != nil {
		return StackResult{}, err
	}

	var result StackResult
	var mutex sync.Mutex
	err = schedule(plan.steps(), plan.limit, func(current step) error {
		bundle := plan.entries[current.name].loaded.Definition
		sink := events
		if shared, isObject := plan.nodes[current.name]; isObject {
			sink = sharedEvents(events, plan.stack.Name, shared.object)
		}
		run, err := nemo.perform(ctx, plan.action(bundle), plan.actionRequest(bundle, sink, false), plan.prepared[current.name])
		if run.Revision != "" {
			mutex.Lock()
			result.Runs = append(result.Runs, run)
			mutex.Unlock()
		}
		if err != nil {
			err = fmt.Errorf("%s/%s: %w", plan.stack.Name, bundle.Name, err)
		}
		return err
	})
	if err != nil {
		return result, err
	}
	if len(request.Only) > 0 {
		return result, nil
	}
	runs, err := nemo.uninstall(ctx, plan.stack.Name, plan.dropped(), request.Purge, events, plan.inventories)
	result.Runs = append(result.Runs, runs...)
	return result, err
}

// Plan works out what Up would leave of the stack, as Up plans before it
// acts: it loads the bundles, reads the credentials and renders what each
// installation declares, and refuses what Up would refuse. It runs no
// action, writes no record, and leaves the stack to whoever holds it.
func (nemo *Nemo) Plan(ctx context.Context, request UpRequest) (_ StackPlan, err error) {
	done, err := nemo.open(ctx, &request.Stack, request.Stack.Name, false)
	if err != nil {
		return StackPlan{}, err
	}
	defer release(done, &err)
	events := progressOf(request.Progress)
	plan, err := nemo.planUp(ctx, request, events)
	if err != nil {
		return StackPlan{}, err
	}
	if _, err := nemo.prepare(ctx, plan, events); err != nil {
		return StackPlan{}, err
	}
	planned(events, plan.stack.Name)
	return StackPlan{Objects: storage.Objects(plan.recorded(len(request.Only) == 0))}, nil
}

// recorded are the installations of the stack as the records have them
// once the up's actions succeeded: each it acts on with the objects it
// declares, as save records them, each object installations share with an
// installation of its own, and, when the up takes the whole stack, none of
// those it uninstalls.
func (plan *upPlan) recorded(whole bool) []storage.Installation {
	after := maps.Clone(plan.present)
	if whole {
		for name := range plan.dropped() {
			delete(after, name)
		}
	}
	for _, bundle := range plan.ordered {
		installation := after[bundle.Name]
		installation.Name = bundle.Name
		installation.Status.Objects = objectsOf(plan.inventories[bundle.Name], installation.Status.Objects)
		after[bundle.Name] = installation
	}
	for _, shared := range plan.shared {
		installation := after[shared.node()]
		installation.Name, installation.Object = shared.node(), &storage.Object{Kind: kindOf(shared.group), Name: shared.name}
		after[shared.node()] = installation
	}
	return slices.Collect(maps.Values(after))
}

// prepare plans the action of each installation, reads its credentials and
// renders what it declares, then what the installations share, and the
// installation of each shared object: all before anything is touched. An
// installation nemo can't render makes the stack go one installation at a
// time, as nemo can't tell what it shares.
func (nemo *Nemo) prepare(ctx context.Context, plan *upPlan, events progress.Sink) ([]progress.Event, error) {
	var warnings []progress.Event
	plan.prepared, plan.inventories, plan.nodes, plan.limit = map[string]actionPlan{}, map[string]*inventory{}, map[string]sharedObject{}, 0
	for i, bundle := range plan.ordered {
		planning(events, plan.stack.Name, "rendering installations", i+1, len(plan.ordered))
		action := plan.action(bundle)
		entry := plan.entries[bundle.Name]
		prepared, err := nemo.plan(ctx, action, plan.actionRequest(bundle, nil, false), &entry.loaded)
		if err == nil {
			err = prepared.readCredentials(action)
		}
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", plan.stack.Name, bundle.Name, err)
		}
		plan.prepared[bundle.Name] = prepared
		declared, err := inventoryOf(ctx, runtime.Request{Bundle: prepared.bundle, Stack: plan.stack.Name, Action: action, Target: nemo.reach(plan.stack.Name, prepared.target), Parameters: prepared.parameters}, prepared.values)
		if err != nil {
			plan.limit = 1
			warnings = append(warnings, unreadable(plan.stack.Name, bundle.Name, err))
			continue
		}
		plan.inventories[bundle.Name] = declared
	}
	shared, err := sharing(orderedNames(plan.ordered), plan.inventories)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w", plan.stack.Name, err)
	}
	if plan.limit == 1 {
		return warnings, nil
	}
	plan.shared = shared
	for _, found := range shared {
		if err := nemo.prepareShared(ctx, plan, found); err != nil {
			return nil, fmt.Errorf("stack %s: %s %s: %w", plan.stack.Name, strings.TrimSuffix(found.group, "s"), found.name, err)
		}
	}
	return warnings, nil
}

// prepareShared makes the bundle of the shared object, and plans its
// installation's action, unless it already ran that bundle.
func (nemo *Nemo) prepareShared(ctx context.Context, plan *upPlan, shared sharedObject) error {
	declarer := plan.entries[shared.declarer]
	made, values, err := sharedBundle(plan.prepared[shared.declarer].bundle, shared)
	if err != nil {
		return err
	}
	name := shared.node()
	entry := stackEntry{
		spec:   storage.InstallationSpec{Name: name, Stack: plan.stack.Name, Bundle: storage.BundleReference{Version: sharedVersion}},
		source: declarer.source,
		loaded: cnab.BundleReference{Definition: made, RelocationMap: declarer.loaded.RelocationMap},
	}
	plan.entries[name] = entry
	if recorded, installed := plan.present[name]; installed && recorded.IsInstalled() {
		if previous, err := nemo.bundleOf(ctx, recorded); err == nil && sameBundle(previous, made) {
			return nil
		}
	}
	action := plan.action(made)
	prepared, err := nemo.plan(ctx, action, plan.actionRequest(made, nil, false), &entry.loaded)
	if err != nil {
		return err
	}
	prepared.values, prepared.given, prepared.read = values, slices.Sorted(maps.Keys(values)), true
	plan.prepared[name], plan.nodes[name] = prepared, shared
	return nil
}

// unreadable warns that nemo can't render an installation's project: it
// can't tell what the installation shares, so the stack goes one
// installation at a time.
func unreadable(stackName, name string, err error) progress.Event {
	return progress.Event{Installation: stackName + "/" + name, Group: "project", State: progress.Warning, Message: fmt.Sprintf("nemo can't read it (%v): the stack goes one installation at a time", err)}
}

// steps are the actions of the plan: the installations of the shared
// objects, then the installations, each after those it depends on and the
// objects it shares, in the order they can go.
func (plan *upPlan) steps() []step {
	var steps []step
	for _, name := range slices.Sorted(maps.Keys(plan.nodes)) {
		steps = append(steps, step{name: name})
	}
	for _, bundle := range plan.ordered {
		after := stack.DependencyNames(bundle)
		for _, shared := range plan.shared {
			if _, acts := plan.nodes[shared.node()]; acts && slices.Contains(shared.users, bundle.Name) {
				after = append(after, shared.node())
			}
		}
		steps = append(steps, step{name: bundle.Name, after: after})
	}
	return levelled(steps)
}

// upPlan is what Up does: the bundles to act on, in the order of their
// dependencies, and what the stack had installed before.
type upPlan struct {
	stack   stack.Stack
	entries map[string]stackEntry
	ordered []cnab.ExtendedBundle
	present map[string]storage.Installation
	// prepared are the actions, planned with their credentials read, and
	// inventories what each installation declares, by name.
	prepared    map[string]actionPlan
	inventories map[string]*inventory
	// shared are the objects the installations share, and nodes those whose
	// installation acts, by the name of their installation.
	shared []sharedObject
	nodes  map[string]sharedObject
	// limit is how many actions run at once: one when nemo can't tell what
	// the installations share, else as many as can.
	limit int
	// sourced are the parameters each bundle reads from an output of a
	// dependency, by bundle: worked out from the dependency's parameters, so
	// known before it runs.
	sourced map[string]map[string]string
	// external are the installations provided outside the stack, by name,
	// and externalOutputs the outputs of theirs read so far.
	external        map[string]storage.External
	externalOutputs map[string]map[string]string
}

// planUp loads the bundles of the stack and the dependencies it does not
// list, checks their dependencies and orders them: all of them, or those Only
// names with their dependencies not installed yet.
func (nemo *Nemo) planUp(ctx context.Context, request UpRequest, events progress.Sink) (*upPlan, error) {
	if err := request.Stack.Validate(); err != nil {
		return nil, err
	}
	loaded, err := nemo.loadStack(ctx, request.Stack, events)
	if err != nil {
		return nil, err
	}
	if err := stack.CheckDependencies(loaded.bundles, loaded.externalNames()); err != nil {
		return nil, fmt.Errorf("stack %s: %w", request.Stack.Name, err)
	}
	ordered, err := stack.Order(loaded.bundles)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w", request.Stack.Name, err)
	}
	planning(events, request.Stack.Name, "reading the records", 0, 0)
	present, err := nemo.present(ctx, request.Stack.Name)
	if err != nil {
		return nil, err
	}
	plan := &upPlan{stack: request.Stack, entries: loaded.entries, ordered: ordered, present: present, external: loaded.external}
	if err := plan.source(); err != nil {
		return nil, fmt.Errorf("stack %s: %w", request.Stack.Name, err)
	}
	if len(request.Only) > 0 {
		return plan, plan.narrow(request.Only)
	}
	return plan, nil
}

// stackBundles are the bundles of a stack, in the order it lists them, then
// the dependencies it does not list, and its external installations.
type stackBundles struct {
	entries  map[string]stackEntry
	bundles  []cnab.ExtendedBundle
	external map[string]storage.External
}

func (loaded *stackBundles) externalNames() map[string]bool {
	names := map[string]bool{}
	for name := range loaded.external {
		names[name] = true
	}
	return names
}

func (loaded *stackBundles) add(entry stackEntry) {
	loaded.entries[entry.loaded.Definition.Name] = entry
	loaded.bundles = append(loaded.bundles, entry.loaded.Definition)
}

// loadStack loads the bundle of each installation of the stack, then the
// dependencies the stack does not list, until none is missing.
func (nemo *Nemo) loadStack(ctx context.Context, stackOf stack.Stack, events progress.Sink) (stackBundles, error) {
	loaded := stackBundles{entries: map[string]stackEntry{}, external: map[string]storage.External{}}
	if err := nemo.loadInstallations(ctx, stackOf, &loaded, events); err != nil {
		return loaded, err
	}
	return loaded, nemo.loadDependencies(ctx, stackOf, &loaded, events)
}

// loadInstallations loads at once the bundle of each installation the stack
// lists, but the external ones, which have none.
func (nemo *Nemo) loadInstallations(ctx context.Context, stackOf stack.Stack, loaded *stackBundles, events progress.Sink) error {
	var listed []storage.InstallationSpec
	given := map[string]bool{}
	for _, spec := range stackOf.Installations {
		if given[spec.Name] {
			return fmt.Errorf("stack %s: installation %s is given twice", stackOf.Name, spec.Name)
		}
		given[spec.Name] = true
		if spec.External != nil {
			loaded.external[spec.Name] = *spec.External
			continue
		}
		listed = append(listed, spec)
	}
	progressed := func() {}
	if len(listed) > 0 {
		progressed = counter(events, stackOf.Name, "loading bundles", len(listed))
	}
	entries, err := atOnce(ctx, len(listed), func(ctx context.Context, i int) (stackEntry, error) {
		spec := listed[i]
		source, err := stackOf.Source(spec)
		if err != nil {
			return stackEntry{}, err
		}
		bundle, err := nemo.load(ctx, source)
		if err != nil {
			return stackEntry{}, err
		}
		if spec.Name != bundle.Definition.Name {
			return stackEntry{}, fmt.Errorf("stack %s: the bundle at %s is %s, not %s", stackOf.Name, source, bundle.Definition.Name, spec.Name)
		}
		spec.Stack = stackOf.Name
		progressed()
		return stackEntry{spec: spec, source: source, loaded: bundle}, nil
	})
	if err != nil {
		return err
	}
	for _, entry := range entries {
		loaded.add(entry)
	}
	return nil
}

// loadDependencies loads the dependencies of the bundles the stack does not
// list, and theirs, until none is missing: those found missing together at
// once.
func (nemo *Nemo) loadDependencies(ctx context.Context, stackOf stack.Stack, loaded *stackBundles, events progress.Sink) error {
	resolver := cnab.Resolver{Tags: nemo.tags}
	external := loaded.externalNames()
	var progressed func()
	for missing := stack.Missing(loaded.bundles, external); len(missing) > 0; missing = stack.Missing(loaded.bundles, external) {
		if progressed == nil {
			progressed = counter(events, stackOf.Name, "loading dependencies", 0)
		}
		entries, err := atOnce(ctx, len(missing), func(ctx context.Context, i int) (stackEntry, error) {
			requirement := missing[i]
			spec, source, bundle, err := nemo.dependency(ctx, stackOf, resolver, requirement)
			if err != nil {
				return stackEntry{}, fmt.Errorf("stack %s: dependency %s: %w", stackOf.Name, requirement.Dependency.Bundle, err)
			}
			progressed()
			return stackEntry{spec: spec, source: source, loaded: bundle}, nil
		})
		if err != nil {
			return err
		}
		for _, entry := range entries {
			loaded.add(entry)
		}
	}
	return nil
}

// atOnce runs the count loads at once, and returns their results in their
// order, or the first error in that order once all are done.
func atOnce[T any](ctx context.Context, count int, load func(ctx context.Context, i int) (T, error)) ([]T, error) {
	results, errs := make([]T, count), make([]error, count)
	var group sync.WaitGroup
	for i := range count {
		group.Go(func() { results[i], errs[i] = load(ctx, i) })
	}
	group.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// source works out the parameters each bundle reads from an output of a
// dependency: the output's value with the dependency's parameters, the
// dependencies first, whether they act or not.
func (plan *upPlan) source() error {
	plan.sourced = map[string]map[string]string{}
	for _, bundle := range plan.ordered {
		if bundle.ParameterSources == nil {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(*bundle.ParameterSources)) {
			key, output, ok := (*bundle.ParameterSources)[name].DependencyOutput()
			if !ok {
				continue
			}
			value, err := plan.dependencyOutput(bundle, key, output)
			if err != nil {
				return fmt.Errorf("%s: parameter %s: %w", bundle.Name, name, err)
			}
			if plan.sourced[bundle.Name] == nil {
				plan.sourced[bundle.Name] = map[string]string{}
			}
			plan.sourced[bundle.Name][name] = value
		}
	}
	return nil
}

// dependencyOutput is the value of the output of the dependency of the
// bundle, by its key in requires, with the dependency's parameters.
func (plan *upPlan) dependencyOutput(bundle cnab.ExtendedBundle, key, output string) (string, error) {
	var requirement cnab.Dependency
	if bundle.Dependencies != nil {
		requirement = bundle.Dependencies.Requires[key]
	}
	name, err := requirement.BundleName()
	if err != nil {
		return "", fmt.Errorf("dependency %s: %w", key, err)
	}
	if external, ok := plan.external[name]; ok {
		return plan.externalOutput(name, external, output)
	}
	entry, ok := plan.entries[name]
	if !ok {
		return "", fmt.Errorf("dependency %s: the stack has no installation %s", key, name)
	}
	dependency := entry.loaded.Definition
	return dependency.OutputValue(output, dependency.OutputLookup(plan.parametersOf(dependency)))
}

// externalOutput reads the output the stack gives the external
// installation, once.
func (plan *upPlan) externalOutput(name string, external storage.External, output string) (string, error) {
	if value, read := plan.externalOutputs[name][output]; read {
		return value, nil
	}
	source, given := external.Outputs[output]
	if !given {
		return "", fmt.Errorf("the external installation %s gives no output %s", name, output)
	}
	value, err := credentials.Read(source)
	if err != nil {
		return "", fmt.Errorf("the output %s of the external installation %s: %w", output, name, err)
	}
	if plan.externalOutputs == nil {
		plan.externalOutputs = map[string]map[string]string{}
	}
	if plan.externalOutputs[name] == nil {
		plan.externalOutputs[name] = map[string]string{}
	}
	plan.externalOutputs[name][output] = value
	return value, nil
}

// narrow keeps the installations only names, and their dependencies not
// installed yet. Backwards, dependants come before their dependencies: those
// join them on the way.
func (plan *upPlan) narrow(only []string) error {
	for _, name := range only {
		if _, external := plan.external[name]; external {
			return fmt.Errorf("installation %s of the stack %s is external: nemo deploys nothing for it", name, plan.stack.Name)
		}
		if _, listed := plan.entries[name]; !listed {
			return fmt.Errorf("stack %s has no installation %s", plan.stack.Name, name)
		}
	}
	wanted := slices.Clone(only)
	for _, bundle := range slices.Backward(plan.ordered) {
		if !slices.Contains(wanted, bundle.Name) {
			continue
		}
		for _, name := range stack.DependencyNames(bundle) {
			if !plan.present[name].IsInstalled() {
				wanted = append(wanted, name)
			}
		}
	}
	plan.ordered = slices.DeleteFunc(plan.ordered, func(bundle cnab.ExtendedBundle) bool { return !slices.Contains(wanted, bundle.Name) })
	return nil
}

// action is install for a bundle the stack does not have installed, else upgrade.
func (plan *upPlan) action(bundle cnab.ExtendedBundle) string {
	if plan.present[bundle.Name].IsInstalled() {
		return cnab.ActionUpgrade
	}
	return cnab.ActionInstall
}

// announce tells each installation pending, with its action, and how many
// services it has, when nemo knows.
func (plan *upPlan) announce(events progress.Sink) {
	for _, bundle := range plan.ordered {
		events.Emit(progress.Event{Installation: plan.stack.Name + "/" + bundle.Name, Group: progress.Installation, State: progress.Pending, Message: plan.action(bundle), Total: serviceCount(plan.inventories[bundle.Name])})
	}
}

// serviceCount counts the services an installation declares: none when nemo
// does not know.
func serviceCount(declared *inventory) int64 {
	if declared == nil {
		return 0
	}
	return int64(len(declared.services))
}

// validated returns the bundles that have a validate action, in order.
func (plan *upPlan) validated() []cnab.ExtendedBundle {
	return slices.DeleteFunc(slices.Clone(plan.ordered), func(bundle cnab.ExtendedBundle) bool {
		_, declared := bundle.Actions[cnab.ActionValidate]
		return !declared
	})
}

// dropped returns the installations of the stack whose bundle it no longer has.
func (plan *upPlan) dropped() map[string]storage.Installation {
	dropped := maps.Clone(plan.present)
	for name := range plan.entries {
		delete(dropped, name)
	}
	return dropped
}

// parametersOf are the parameters of the action on the bundle: the stack's
// the bundle declares, under the installation's own, then those it reads
// from an output of a dependency, unless given.
func (plan *upPlan) parametersOf(bundle cnab.ExtendedBundle) map[string]string {
	parameters := map[string]string{}
	for name, value := range plan.stack.Parameters {
		if _, declared := bundle.Parameters[name]; declared {
			parameters[name] = value
		}
	}
	maps.Copy(parameters, plan.entries[bundle.Name].spec.Parameters)
	for name, value := range plan.sourced[bundle.Name] {
		if _, given := parameters[name]; !given {
			parameters[name] = value
		}
	}
	return parameters
}

// actionRequest is the request of the action on the bundle: its parameters,
// and the credentials of the stack and of the installation.
func (plan *upPlan) actionRequest(bundle cnab.ExtendedBundle, events progress.Sink, validate bool) ActionRequest {
	entry := plan.entries[bundle.Name]
	parameters := plan.parametersOf(bundle)
	if entry.spec.Override != "" {
		parameters[cnab.ParameterOverride] = entry.spec.Override
	}
	spec := entry.spec
	spec.Parameters, spec.Override = parameters, ""
	// The manifest's overrides were checked when the stack was read.
	extended, _ := credentials.WithOverride(bundle, entry.spec.Override)
	spec.Credentials = credentials.Merge(extended, plan.stack.Credentials, entry.spec.Credentials)
	return ActionRequest{
		InstallationSpec:  spec,
		BundleSource:      entry.source,
		Target:            plan.stack.Target,
		Installer:         plan.stack.Installer,
		Progress:          events,
		Validate:          validate,
		ReplaceParameters: true,
	}
}

// actOn runs the action of the plan on the bundle: its validate action when validate is set.
func (nemo *Nemo) actOn(ctx context.Context, plan *upPlan, bundle cnab.ExtendedBundle, events progress.Sink, validate bool) (Run, error) {
	entry := plan.entries[bundle.Name]
	run, err := nemo.act(ctx, plan.action(bundle), plan.actionRequest(bundle, events, validate), &entry.loaded)
	if err != nil {
		err = fmt.Errorf("%s/%s: %w", plan.stack.Name, bundle.Name, err)
	}
	return run, err
}

// dependency loads a dependency the stack does not list: from the
// stack's remote first, at the version of the bundle that
// requires it, which is how a build's or a kit's bundles are found; else
// from where the dependency says, at the version its ranges allow, as
// Porter does. A bundle the remote has must satisfy the ranges.
func (nemo *Nemo) dependency(ctx context.Context, stackOf stack.Stack, resolver cnab.Resolver, requirement stack.Requirement) (storage.InstallationSpec, string, cnab.BundleReference, error) {
	dependency := requirement.Dependency
	name, err := dependency.BundleName()
	if err != nil {
		return storage.InstallationSpec{}, "", cnab.BundleReference{}, err
	}
	spec := storage.InstallationSpec{Name: name, Stack: stackOf.Name, Bundle: storage.BundleReference{Version: requirement.Dependant.Version}}
	if stackOf.Remote != "" {
		source, err := stackOf.Source(spec)
		if err != nil {
			return spec, "", cnab.BundleReference{}, err
		}
		if loaded, err := nemo.load(ctx, source); err == nil && loaded.Definition.Name == name {
			if err := dependency.Allows(loaded.Definition.Version); err != nil {
				return spec, "", cnab.BundleReference{}, fmt.Errorf("the stack's remote has it at %s: %w", source, err)
			}
			spec.Bundle.Version = loaded.Definition.Version
			return spec, source, loaded, nil
		}
	}
	reference, err := resolver.ResolveVersion(ctx, dependency.Name, dependency)
	if err != nil {
		return spec, "", cnab.BundleReference{}, err
	}
	source := "docker://" + reference.String()
	loaded, err := nemo.load(ctx, source)
	spec.Bundle = storage.BundleReference{Repository: reference.Repository(), Version: reference.Tag()}
	return spec, source, loaded, err
}

// stackEntry is an installation of the stack, and the bundle it names.
type stackEntry struct {
	spec   storage.InstallationSpec
	source string
	loaded cnab.BundleReference
}

// Down uninstalls every installation of the stack, dependants first. It
// needs nothing but the stack's name: the rest comes from the installations.
// A stack with nothing installed is already down.
func (nemo *Nemo) Down(ctx context.Context, request DownRequest) (_ StackResult, err error) {
	events := progressOf(request.Progress)
	planning(events, request.Name, "opening the records", 0, 0)
	done, err := nemo.open(ctx, request.Manifest, request.Name, true)
	if err != nil {
		return StackResult{}, err
	}
	defer release(done, &err)
	planning(events, request.Name, "reading the records", 0, 0)
	present, err := nemo.present(ctx, request.Name)
	if err != nil {
		return StackResult{}, err
	}
	if len(present) == 0 {
		planned(events, request.Name)
	}
	runs, err := nemo.uninstall(ctx, request.Name, present, request.Purge, events, nil)
	return StackResult{Runs: runs}, err
}

// present returns the installations of the stack that may have something on
// the target, by bundle name: all but the uninstalled, those whose install
// failed included.
func (nemo *Nemo) present(ctx context.Context, stackName string) (map[string]storage.Installation, error) {
	installations, err := nemo.records(stackName).ListInstallations(ctx, stackName)
	if err != nil {
		return nil, err
	}
	present := map[string]storage.Installation{}
	for _, installation := range installations {
		if !installation.IsUninstalled() {
			present[installation.Name] = installation
		}
	}
	return present, nil
}

// uninstall uninstalls the installations, each once those that depend on
// it are gone, and the creator of an object they share after its other
// users, beside the others that can. The installations kept are those the
// stack still has: one that shares a volume with them keeps its volumes, even
// with purge.
func (nemo *Nemo) uninstall(ctx context.Context, stackName string, installations map[string]storage.Installation, purge bool, events progress.Sink, kept map[string]*inventory) ([]Run, error) {
	events = progressOf(events)
	bundles := make([]cnab.ExtendedBundle, 0, len(installations))
	for i, name := range slices.Sorted(maps.Keys(installations)) {
		planning(events, stackName, "loading bundles", i+1, len(installations))
		bundle, err := nemo.bundleOf(ctx, installations[name])
		if err != nil {
			return nil, err
		}
		bundles = append(bundles, bundle)
	}
	ordered, err := stack.Order(bundles)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w", stackName, err)
	}

	limit, inventories := 0, map[string]*inventory{}
	var warnings []progress.Event
	for i, bundle := range ordered {
		planning(events, stackName, "rendering installations", i+1, len(ordered))
		installation := installations[bundle.Name]
		declared, err := inventoryOf(ctx, runtime.Request{Bundle: bundle, Stack: stackName, Action: cnab.ActionUninstall, Target: nemo.reach(stackName, installation.Target), Parameters: installation.Parameters}, nil)
		if err != nil {
			limit = 1
			warnings = append(warnings, unreadable(stackName, bundle.Name, err))
			continue
		}
		inventories[bundle.Name] = declared
	}
	// What the installations declare orders them: they were installed, and can't be refused any more.
	objects := map[string]object{}
	users := map[object][]string{}
	for _, bundle := range ordered {
		if key, isObject := sharedOf(bundle, inventories[bundle.Name]); isObject {
			objects[bundle.Name] = key
		}
	}
	for _, bundle := range ordered {
		if _, isObject := objects[bundle.Name]; isObject || inventories[bundle.Name] == nil {
			continue
		}
		for key := range inventories[bundle.Name].objects {
			users[key] = append(users[key], bundle.Name)
		}
	}

	var steps []step
	for _, bundle := range ordered {
		var after []string
		if key, isObject := objects[bundle.Name]; isObject {
			after = users[key]
		}
		for _, other := range ordered {
			if slices.Contains(stack.DependencyNames(other), bundle.Name) {
				after = append(after, other.Name)
			}
		}
		steps = append(steps, step{name: bundle.Name, after: after})
	}
	// An object installations shared before it had an installation of its own goes with the first of them, after the others.
	if limit != 1 {
		shared, _ := sharing(orderedNames(ordered), inventories)
		for _, found := range shared {
			if slices.Contains(slices.Collect(maps.Values(objects)), found.object) {
				continue
			}
			first := slices.IndexFunc(steps, func(current step) bool { return current.name == found.users[0] })
			steps[first].after = append(steps[first].after, found.users[1:]...)
		}
	}
	// Shown, and started, in the order they go: by what each waits for, then by name.
	steps = levelled(steps)
	if len(installations) > 0 {
		planned(events, stackName)
	}
	for _, current := range steps {
		if key, isObject := objects[current.name]; isObject {
			events.Emit(progress.Event{Installation: stackName, Group: key.group, Item: key.name, State: progress.Pending, Message: fmt.Sprintf("shared by %d installations", len(users[key]))})
			continue
		}
		events.Emit(progress.Event{Installation: stackName + "/" + current.name, Group: progress.Installation, State: progress.Pending, Message: cnab.ActionUninstall, Total: serviceCount(inventories[current.name])})
	}
	for _, warning := range warnings {
		events.Emit(warning)
	}

	var runs []Run
	var mutex sync.Mutex
	err = schedule(steps, limit, func(current step) error {
		bundle := ordered[slices.IndexFunc(ordered, func(bundle cnab.ExtendedBundle) bool { return bundle.Name == current.name })]
		sink := events
		if key, isObject := objects[bundle.Name]; isObject {
			sink = sharedEvents(events, stackName, key)
		}
		var parameters map[string]string
		if _, declared := bundle.Parameters[cnab.ParameterPurge]; declared && purge {
			if still := sharedVolumes(inventories[bundle.Name], kept); len(still) > 0 {
				for _, volume := range slices.Sorted(maps.Keys(still)) {
					sink.Emit(progress.Event{Installation: stackName + "/" + bundle.Name, Group: groupVolumes, Item: volume, State: progress.Warning, Message: "kept: " + strings.Join(still[volume], ", ") + " still uses it"})
				}
			} else {
				parameters = map[string]string{cnab.ParameterPurge: strconv.FormatBool(purge)}
			}
		}
		spec := storage.InstallationSpec{Name: bundle.Name, Stack: stackName, Parameters: parameters, Credentials: nemo.manifestCredentials(stackName, bundle)}
		run, err := nemo.Uninstall(ctx, ActionRequest{InstallationSpec: spec, Progress: sink})
		if run.Revision != "" {
			mutex.Lock()
			runs = append(runs, run)
			mutex.Unlock()
		}
		if err != nil {
			return fmt.Errorf("%s/%s: %w", stackName, bundle.Name, err)
		}
		return nil
	})
	return runs, err
}

// manifestCredentials are the credentials the manifest of the operation
// gives the bundle, the stack's under the installation's own: those the
// records keep without their value.
func (nemo *Nemo) manifestCredentials(stackName string, bundle cnab.ExtendedBundle) []valuesource.Strategy {
	nemo.mutex.Lock()
	defer nemo.mutex.Unlock()
	opened, ok := nemo.opened[stackName]
	if !ok || opened.manifest == nil {
		return nil
	}
	var own []valuesource.Strategy
	extended := bundle
	for _, installation := range opened.manifest.Installations {
		if installation.Name == bundle.Name {
			own = installation.Credentials
			extended, _ = credentials.WithOverride(bundle, installation.Override)
		}
	}
	return credentials.Merge(extended, opened.manifest.Credentials, own)
}

// planning tells where the preparation of the stack's operation stands.
func planning(events progress.Sink, stackName, step string, current, total int) {
	events.Emit(progress.Event{Installation: stackName, Group: progress.Plan, State: progress.Working, Message: step, Current: int64(current), Total: int64(total)})
}

// planned tells the stack is ready to act on.
func planned(events progress.Sink, stackName string) {
	events.Emit(progress.Event{Installation: stackName, Group: progress.Plan, State: progress.Done})
}

// counter tells the step started, and returns what tells one more of its
// total done.
func counter(events progress.Sink, stackName, step string, total int) func() {
	var mutex sync.Mutex
	done := 0
	planning(events, stackName, step, done, total)
	return func() {
		mutex.Lock()
		defer mutex.Unlock()
		done++
		planning(events, stackName, step, done, total)
	}
}
