package nemo

import (
	"context"
	"errors"
	"fmt"

	"github.com/cnabio/cnab-go/valuesource"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/runtime"
	"github.com/sntns/nemo/pkg/stack"
	"github.com/sntns/nemo/pkg/storage"
	"github.com/sntns/nemo/pkg/storage/volume"
	"github.com/sntns/nemo/pkg/target"
)

// ManagedError is a write refused on a stack another tool manages.
type ManagedError struct {
	Stack string
	Owner string
}

func (managed *ManagedError) Error() string {
	return fmt.Sprintf("stack %s is managed by %s: change it there, or give --force to write it anyway, which %s undoes at its next run", managed.Stack, managed.Owner, managed.Owner)
}

// session is what the operations under way on a stack share: its manifest,
// when nemo has it, and the store of its records on its target, when they
// are there.
type session struct {
	manifest *stack.Stack
	store    targetRecords
	users    int
}

// records is the store of the stack's records: its target's, while an
// operation has it open, else the home's.
func (nemo *Nemo) records(stack string) storage.Store {
	nemo.mutex.Lock()
	defer nemo.mutex.Unlock()
	if opened, ok := nemo.opened[stack]; ok && opened.store != nil {
		return opened.store
	}
	return nemo.store
}

// reach is the target an operation on the stack reaches, and how. A stack
// that keeps its records on its target is where its manifest says: whoever
// reaches the target can write what its records say. Else it is the one
// given, with the TLS the operation's manifest gives its address: the one a
// record keeps was where the action ran, a file of another machine perhaps.
func (nemo *Nemo) reach(stack string, deployment target.Target) target.Target {
	nemo.mutex.Lock()
	defer nemo.mutex.Unlock()
	opened, ok := nemo.opened[stack]
	if !ok || opened.manifest == nil {
		return deployment
	}
	if opened.store != nil {
		return opened.manifest.Target
	}
	if given := opened.manifest.Target; given.Host == deployment.Host && given.TLS != nil {
		deployment.TLS = given.TLS
	}
	return deployment
}

// sessionOf returns what an operation under way on the stack knows of it:
// its manifest, when nemo has it, and whether its records are on its
// target.
func (nemo *Nemo) sessionOf(name string) (*stack.Stack, bool) {
	nemo.mutex.Lock()
	defer nemo.mutex.Unlock()
	opened, ok := nemo.opened[name]
	if !ok {
		return nil, false
	}
	return opened.manifest, opened.store != nil
}

// open starts an operation on the stack: with its manifest, given or the
// home's, and its records, opened when the manifest keeps them on its
// target; held for writing, the stack is the operation's alone. It returns
// what ends the operation. An operation within another shares its session.
func (nemo *Nemo) open(ctx context.Context, manifest *stack.Stack, name string, held bool) (func() error, error) {
	nothing := func() error { return nil }
	if name == "" {
		return nothing, nil
	}
	nemo.mutex.Lock()
	if opened, ok := nemo.opened[name]; ok {
		opened.users++
		nemo.mutex.Unlock()
		return func() error { return nemo.close(ctx, name) }, nil
	}
	nemo.mutex.Unlock()

	if manifest == nil && nemo.manifests != nil {
		loaded, err := nemo.manifests.Load(name)
		switch {
		case errors.Is(err, storage.ErrNotFound):
		case err != nil:
			return nil, err
		default:
			manifest = &loaded
		}
	}
	if manifest == nil {
		return nothing, nil
	}
	opened := &session{manifest: manifest, users: 1}
	end := func() error { return nemo.close(ctx, name) }
	if manifest.Records == stack.RecordsTarget {
		records, err := nemo.openTarget(ctx, *manifest, held)
		if err != nil {
			return nil, err
		}
		opened.store = dataOnly{records}
		if held {
			if err := nemo.claim(ctx, records, name); err != nil {
				return nil, errors.Join(err, records.Close(ctx))
			}
		}
	}
	nemo.mutex.Lock()
	if nemo.opened == nil {
		nemo.opened = map[string]*session{}
	}
	nemo.opened[name] = opened
	nemo.mutex.Unlock()
	return end, nil
}

// claim refuses a stack another tool manages, unless forced, and records
// this nemo's tool as the stack's manager when it has one.
func (nemo *Nemo) claim(ctx context.Context, store targetRecords, name string) error {
	owner := store.Owner()
	if owner != "" && owner != nemo.owner && !nemo.force {
		return &ManagedError{Stack: name, Owner: owner}
	}
	if nemo.owner != "" && owner != nemo.owner {
		return store.SetOwner(ctx, nemo.owner)
	}
	return nil
}

func (nemo *Nemo) close(ctx context.Context, name string) error {
	nemo.mutex.Lock()
	opened := nemo.opened[name]
	opened.users--
	if opened.users > 0 {
		nemo.mutex.Unlock()
		return nil
	}
	delete(nemo.opened, name)
	nemo.mutex.Unlock()
	if opened.store == nil {
		return nil
	}
	return opened.store.Close(ctx)
}

// targetRecords is the store of a stack's records on its target.
type targetRecords interface {
	storage.Store
	Owner() string
	SetOwner(ctx context.Context, owner string) error
	Close(ctx context.Context) error
}

// openTarget opens the records the manifest keeps on its target, through
// the target's Docker.
func openTarget(ctx context.Context, manifest stack.Stack, held bool) (targetRecords, error) {
	api, err := runtime.Connect(manifest.Target)
	if err != nil {
		return nil, err
	}
	store, err := volume.Open(ctx, api, manifest.Name, manifest.Target.Volumes, held)
	if err != nil {
		return nil, errors.Join(err, api.Close())
	}
	return connected{Store: store, api: api}, nil
}

// connected is a store of records on a target, which closes the
// connection to the target's Docker with it.
type connected struct {
	*volume.Store
	api client.APIClient
}

func (store connected) Close(ctx context.Context) error {
	return errors.Join(store.Store.Close(ctx), store.api.Close())
}

// dataOnly keeps the records on a target to data: whoever reaches the
// target can write them, so nemo writes there no credential or TLS source,
// nor where its kubeconfig is, and reads none back from there.
type dataOnly struct{ targetRecords }

func (store dataOnly) GetInstallation(ctx context.Context, stack, name string) (storage.Installation, error) {
	installation, err := store.targetRecords.GetInstallation(ctx, stack, name)
	return withoutSources(installation), err
}

func (store dataOnly) ListInstallations(ctx context.Context, stack string) ([]storage.Installation, error) {
	installations, err := store.targetRecords.ListInstallations(ctx, stack)
	for i := range installations {
		installations[i] = withoutSources(installations[i])
	}
	return installations, err
}

func (store dataOnly) SaveInstallation(ctx context.Context, installation storage.Installation) error {
	return store.targetRecords.SaveInstallation(ctx, withoutSources(installation))
}

func (store dataOnly) SaveRun(ctx context.Context, stack, name string, run cnab.Claim) error {
	custom, ok := run.Custom.(storage.RunCustom)
	if !ok {
		return fmt.Errorf("the run of %s/%s holds %T: the records on the target keep what nemo records alone", stack, name, run.Custom)
	}
	custom.Target.TLS, custom.Installer = nil, withoutKubeconfig(custom.Installer)
	names := make([]valuesource.Strategy, len(custom.Credentials))
	for i, credential := range custom.Credentials {
		names[i] = valuesource.Strategy{Name: credential.Name}
	}
	custom.Credentials = names
	run.Custom = custom
	return store.targetRecords.SaveRun(ctx, stack, name, run)
}

// withoutSources is the installation without its credentials, the TLS of
// its target and where its kubeconfig is.
func withoutSources(installation storage.Installation) storage.Installation {
	installation.Credentials, installation.Target.TLS = nil, nil
	installation.Installer = withoutKubeconfig(installation.Installer)
	return installation
}

func withoutKubeconfig(installer target.Installer) target.Installer {
	if installer.Kubernetes != nil {
		kubernetes := *installer.Kubernetes
		kubernetes.Kubeconfig = ""
		installer.Kubernetes = &kubernetes
	}
	return installer
}

// release closes what open opened, and keeps its error when there is none.
func release(done func() error, err *error) {
	*err = errors.Join(*err, done())
}
