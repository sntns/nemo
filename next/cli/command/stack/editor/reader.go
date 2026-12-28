package editor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sntns/nemo/next/pkg/engine"
)

// maxConcurrentReads is how many bundles are read at once.
const maxConcurrentReads = 8

// reader reads the bundles, their versions and the folders while the person answers. It
// keeps what it read by address, so that nothing is read twice. Its methods run in the
// goroutine of the model, and the functions that they return in others.
type reader struct {
	ctx    context.Context
	engine Engine
	// slots has an element for each bundle that is being read.
	slots    chan struct{}
	bundles  map[string]bundleRead
	versions map[string]versionsRead
	folders  map[string]folderRead
}

// bundleRead is a bundle that is being read, or its description, or an error.
type bundleRead struct {
	address    string
	isReading  bool
	bundleInfo *engine.BundleInfo
	err        error
}

// versionsRead has the tags of a repository.
type versionsRead struct {
	repository string
	isReading  bool
	tags       []string
	err        error
}

// folderRead has the bundles of the OCI layouts of a folder, by name: api for api.oci.
type folderRead struct {
	folder    string
	isReading bool
	bundles   map[string]*engine.BundleInfo
	err       error
}

func newReader(ctx context.Context, nemoEngine Engine) *reader {
	return &reader{
		ctx:      ctx,
		engine:   nemoEngine,
		slots:    make(chan struct{}, maxConcurrentReads),
		bundles:  map[string]bundleRead{},
		versions: map[string]versionsRead{},
		folders:  map[string]folderRead{},
	}
}

// startReading returns the command that reads what the question and the review need and that
// is not read yet.
func (d *draft) startReading(q question) tea.Cmd {
	var commands []tea.Cmd
	for _, installation := range d.manifest.Installations {
		address := d.getBundleAddress(installation)
		if address != "" {
			commands = append(commands, d.reader.readBundle(address))
		}
	}
	if q.kind == questionVersion {
		repository := d.findVersionRepository(q.name)
		if repository.address != "" {
			commands = append(commands, d.reader.readVersions(repository.address))
		}
	}
	if q.kind == questionLayouts {
		folder, _ := parseFolderRemote(d.manifest.Remote)
		commands = append(commands, d.reader.readFolder(folder))
	}
	return tea.Batch(commands...)
}

// keep keeps what a command read. The other messages are not for the reader.
func (r *reader) keep(message tea.Msg) {
	switch message := message.(type) {
	case bundleRead:
		r.bundles[message.address] = message
	case versionsRead:
		r.versions[message.repository] = message
	case folderRead:
		r.folders[message.folder] = message
		for bundleName, bundleInfo := range message.bundles {
			address := formatLayoutAddress(message.folder, bundleName)
			r.bundles[address] = bundleRead{address: address, bundleInfo: bundleInfo}
		}
	}
}

// isReading is true if something is being read.
func (r *reader) isReading() bool {
	for _, read := range r.bundles {
		if read.isReading {
			return true
		}
	}
	for _, read := range r.versions {
		if read.isReading {
			return true
		}
	}
	for _, read := range r.folders {
		if read.isReading {
			return true
		}
	}
	return false
}

// forgetErrors makes the reader read again what it could not read: the person may have run
// docker login meanwhile.
func (r *reader) forgetErrors() {
	for address, read := range r.bundles {
		if read.err != nil {
			delete(r.bundles, address)
		}
	}
	for repository, read := range r.versions {
		if read.err != nil {
			delete(r.versions, repository)
		}
	}
}

func (r *reader) readBundle(address string) tea.Cmd {
	if _, isKnown := r.bundles[address]; isKnown {
		return nil
	}
	r.bundles[address] = bundleRead{address: address, isReading: true}
	return func() tea.Msg {
		bundleInfo, err := r.inspectBundle(address)
		return bundleRead{address: address, bundleInfo: bundleInfo, err: err}
	}
}

func (r *reader) inspectBundle(address string) (*engine.BundleInfo, error) {
	r.slots <- struct{}{}
	defer func() { <-r.slots }()
	return r.engine.InspectBundle(r.ctx, address)
}

func (r *reader) readVersions(repository string) tea.Cmd {
	if _, isKnown := r.versions[repository]; isKnown {
		return nil
	}
	r.versions[repository] = versionsRead{repository: repository, isReading: true}
	return func() tea.Msg {
		tags, err := r.engine.ListTags(r.ctx, repository)
		return versionsRead{repository: repository, tags: tags, err: err}
	}
}

// readFolder always reads the folder again: the person may have built a bundle meanwhile.
func (r *reader) readFolder(folder string) tea.Cmd {
	if r.folders[folder].isReading {
		return nil
	}
	r.folders[folder] = folderRead{folder: folder, isReading: true}
	return func() tea.Msg {
		bundles, err := r.inspectLayouts(folder)
		return folderRead{folder: folder, bundles: bundles, err: err}
	}
}

func (r *reader) inspectLayouts(folder string) (map[string]*engine.BundleInfo, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the folder %s does not exist", folder)
	}
	if err != nil {
		return nil, err
	}

	bundles := map[string]*engine.BundleInfo{}
	var firstError error
	for _, entry := range entries {
		bundleName, isLayout := strings.CutSuffix(entry.Name(), ".oci")
		if !isLayout {
			continue
		}
		bundleInfo, err := r.inspectBundle(formatLayoutAddress(folder, bundleName))
		if err != nil && firstError == nil {
			firstError = err
		}
		// A layout may also be that of an image, such as the one of the installer.
		if err == nil {
			bundles[bundleName] = bundleInfo
		}
	}
	if len(bundles) == 0 && firstError != nil {
		return nil, fmt.Errorf("no bundle in %s: %w", folder, firstError)
	}
	if len(bundles) == 0 {
		return nil, fmt.Errorf("no bundle in %s: expected folders such as api.oci, which nemo bundle build -o oci:api.oci writes", folder)
	}
	return bundles, nil
}

func formatLayoutAddress(folder, bundleName string) string {
	return folderPrefix + filepath.Join(folder, bundleName+".oci")
}
