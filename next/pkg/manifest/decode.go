package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"

	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/decode"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// configurationKey is a key that target had until nemo 0.21. Its keys are now
// directly under target.
const configurationKey = "configuration"

// Decode reads a manifest in YAML or JSON, and the files of the overrides that
// are written {file: PATH}. The relative paths of the document start from
// baseDirectory. Decode makes them absolute, except that of Records.
func Decode(data []byte, baseDirectory string) (*Manifest, error) {
	// Decoding into a value refuses a key that is written twice and an alias that
	// contains itself. Decoding into a node does not.
	var header map[string]any
	if err := yaml.Unmarshal(data, &header); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var documentNode yaml.Node
	if err := decoder.Decode(&documentNode); err != nil && !errors.Is(err, io.EOF) {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	var secondDocumentNode yaml.Node
	if err := decoder.Decode(&secondDocumentNode); !errors.Is(err, io.EOF) {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "only one YAML document is allowed, but there is another one after ---")
	}

	// Check the version first. Otherwise, the error for a manifest of another
	// nemo would be about a key that this nemo does not know.
	documentVersion := header["schemaVersion"]
	if documentVersion == nil {
		message := fmt.Sprintf("schemaVersion is missing: add schemaVersion: %d. If nemo 0.21 or earlier installed this stack, first run nemo down with that version", SchemaVersion)
		targetDocument, _ := header["target"].(map[string]any)
		if targetDocument[configurationKey] != nil {
			message += ". Then move the keys of target." + configurationKey + " under target"
		}
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s", message)
	}
	if documentVersion != SchemaVersion {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "schemaVersion %v is not supported: this version of nemo only supports %d", documentVersion, SchemaVersion)
	}

	rootNode := resolveAliases(documentNode.Content[0])
	checker := documentChecker{}
	checker.checkNode(documentPlace{}, rootNode, reflect.TypeFor[Manifest]())
	if len(checker.diagnostics) > 0 {
		return nil, checker.diagnostics
	}
	convertedRoot, err := convertNode(rootNode)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	document, _ := convertedRoot.(map[string]any) // the checker refuses any other type

	// Replace each override written {file: PATH} with the content of the file.
	overrideErrors := []error{}
	installationDocuments, _ := document["installations"].([]any)
	for index, item := range installationDocuments {
		installationDocument, _ := item.(map[string]any)
		overrideReference, ok := installationDocument["override"].(map[string]any)
		if !ok {
			continue
		}
		overrideFile, ok := overrideReference["file"].(string)
		if !ok || overrideFile == "" || len(overrideReference) != 1 {
			overrideErrors = append(overrideErrors, fmt.Errorf("installations[%d].override: expected a compose document as a string, or {file: PATH}", index))
			continue
		}
		if !filepath.IsAbs(overrideFile) {
			overrideFile = filepath.Join(baseDirectory, overrideFile)
		}
		override, err := os.ReadFile(overrideFile)
		if err != nil {
			overrideErrors = append(overrideErrors, fmt.Errorf("installations[%d].override: %w", index, err))
			continue
		}
		installationDocument["override"] = string(override)
	}
	if err := errors.Join(overrideErrors...); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	manifest := &Manifest{}
	if err := decode.Strict(document, manifest); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	manifest.BaseDirectory = baseDirectory
	if err := manifest.resolvePaths(); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	return manifest, nil
}
