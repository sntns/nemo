// Package manifest has the manifest of a stack: the target, the installations,
// and the sources of their inputs. The user writes it. Every front end gives a
// manifest to the engine. The CLI reads it from a file, and the Terraform
// provider builds it from a configuration.
//
// This package does not know which drivers, orchestrators and records stores
// exist.
package manifest

import (
	"fmt"
	"slices"
	"strings"
)

// SchemaVersion is the version of the manifest that this nemo reads.
const SchemaVersion = 1

// DefaultHistory is the default of Manifest.History.
const DefaultHistory = 10

// Manifest describes a stack.
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Name          string `json:"name"`
	Target        Target `json:"target"`
	// Records is the location of the records: a folder, relative to
	// BaseDirectory, or a URL such as s3://bucket/prefix. If it is empty, the
	// front end chooses the location.
	Records string `json:"records,omitempty"`
	// Remote is the template of the address of the bundles that only have a
	// version, such as
	// docker://registry.example.com/shop/{{.Component}}:{{.Version}}.
	// Component is the name of the installation.
	Remote    string    `json:"remote,omitempty"`
	Installer Installer `json:"installer,omitzero"`
	// Parameters and Credentials are for every installation whose bundle
	// declares them. Those of the installation win.
	Parameters  map[string]Value   `json:"parameters,omitempty"`
	Credentials []Credential       `json:"credentials,omitempty"`
	Networks    map[string]Network `json:"networks,omitempty"`
	Volumes     map[string]Volume  `json:"volumes,omitempty"`
	// History is the number of runs of each installation that the records keep.
	History       int            `json:"history,omitempty"`
	Installations []Installation `json:"installations"`

	// BaseDirectory is the folder that the relative paths start from. It is not
	// in the document.
	BaseDirectory string `json:"-"`
	// File is the name of the file, such as shop.yaml, for the messages.
	File string `json:"-"`
}

// Network is a network that the installations share. It has the keys of compose.
type Network struct {
	Name       string            `json:"name,omitempty"`
	External   *bool             `json:"external,omitempty"`
	Driver     string            `json:"driver,omitempty"`
	Options    map[string]string `json:"driver_opts,omitempty"`
	Internal   *bool             `json:"internal,omitempty"`
	Attachable *bool             `json:"attachable,omitempty"`
	EnableIPv4 *bool             `json:"enable_ipv4,omitempty"`
	EnableIPv6 *bool             `json:"enable_ipv6,omitempty"`
	IPAM       *IPAM             `json:"ipam,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
}

// HasSettings returns true if the manifest says more of the network than its name and
// who creates it.
func (n Network) HasSettings() bool {
	return n.Driver != "" ||
		len(n.Options) > 0 ||
		n.Internal != nil ||
		n.Attachable != nil ||
		n.EnableIPv4 != nil ||
		n.EnableIPv6 != nil ||
		n.IPAM != nil ||
		len(n.Labels) > 0
}

// IPAM is how the addresses of a network are chosen.
type IPAM struct {
	Driver  string            `json:"driver,omitempty"`
	Options map[string]string `json:"options,omitempty"`
	Config  []IPAMPool        `json:"config,omitempty"`
}

// IPAMPool is a subnet of a network.
type IPAMPool struct {
	Subnet             string            `json:"subnet,omitempty"`
	IPRange            string            `json:"ip_range,omitempty"`
	Gateway            string            `json:"gateway,omitempty"`
	AuxiliaryAddresses map[string]string `json:"aux_addresses,omitempty"`
}

// Volume is a volume that the installations share. It has the keys of compose.
type Volume struct {
	Name     string            `json:"name,omitempty"`
	External *bool             `json:"external,omitempty"`
	Driver   string            `json:"driver,omitempty"`
	Options  map[string]string `json:"driver_opts,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
}

// HasSettings returns true if the manifest says more of the volume than its name and who
// creates it.
func (v Volume) HasSettings() bool {
	return v.Driver != "" || len(v.Options) > 0 || len(v.Labels) > 0
}

// DisplayName returns the name of the manifest for a message.
func (m *Manifest) DisplayName() string {
	if m.File == "" {
		return "the manifest"
	}
	return m.File
}

// RecordsLocation returns Records. The path of a folder is made absolute.
func (m *Manifest) RecordsLocation() string {
	if m.Records == "" || strings.Contains(m.Records, "://") {
		return m.Records
	}
	return makePathAbsolute(m.Records, m.BaseDirectory)
}

// FindInstallation returns the installation that has this name, and whether the
// manifest lists it.
func (m *Manifest) FindInstallation(name string) (Installation, bool) {
	index := slices.IndexFunc(m.Installations, func(installation Installation) bool {
		return installation.Name == name
	})
	if index < 0 {
		return Installation{}, false
	}
	return m.Installations[index], true
}

// BundleAddress returns the address of the bundle of an installation. It is its
// file, or its repository with its version, or Remote with its name and its
// version.
func (m *Manifest) BundleAddress(installation Installation) (string, error) {
	bundle := installation.Bundle
	if bundle.File != "" {
		return MakeAddressAbsolute(bundle.File, m.BaseDirectory), nil
	}
	if bundle.Repository != "" {
		repository := strings.TrimPrefix(bundle.Repository, "docker://")
		return "docker://" + repository + ":" + bundle.Version, nil
	}

	address, err := m.formatRemote(installation.Name, bundle.Version)
	if err != nil {
		return "", fmt.Errorf("remote: %w", err)
	}
	return MakeAddressAbsolute(address, m.BaseDirectory), nil
}
