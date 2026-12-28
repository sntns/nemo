package cnab

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"net/url"
	"sync"

	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaFiles has the JSON schemas of the extensions. schemas/README.md says
// where each one comes from.
//
//go:embed schemas/*.json
var schemaFiles embed.FS

// compileSchemas compiles the schemas of the extensions, by the name of their
// file. It does it once: a command reads many bundles.
var compileSchemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	files, err := schemaFiles.ReadDir("schemas")
	if err != nil {
		return nil, err
	}

	compiledSchemas := map[string]*jsonschema.Schema{}
	for _, file := range files {
		schemaJSON, err := schemaFiles.ReadFile("schemas/" + file.Name())
		if err != nil {
			return nil, err
		}
		schemaDocument, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
		if err != nil {
			return nil, fmt.Errorf("schemas/%s: %w", file.Name(), err)
		}

		// The errors show this address.
		schemaURL := "embed:///schemas/" + file.Name()
		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource(schemaURL, schemaDocument); err != nil {
			return nil, fmt.Errorf("schemas/%s: %w", file.Name(), err)
		}
		compiledSchema, err := compiler.Compile(schemaURL)
		if err != nil {
			return nil, fmt.Errorf("compile schemas/%s: %w", file.Name(), err)
		}
		compiledSchemas[file.Name()] = compiledSchema
	}
	return compiledSchemas, nil
})

// validateExtension checks the content of an extension against the schema in a
// file of schemas/.
func validateExtension(schemaFile string, contentJSON []byte) error {
	compiledSchemas, err := compileSchemas()
	if err != nil {
		return fmt.Errorf("load embedded schemas: %w", err)
	}
	compiledSchema, ok := compiledSchemas[schemaFile]
	if !ok {
		return fmt.Errorf("no embedded schema %s", schemaFile)
	}

	content, err := jsonschema.UnmarshalJSON(bytes.NewReader(contentJSON))
	if err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	return compiledSchema.Validate(content)
}

// validateValue checks a value against a definition of a bundle, which is a JSON
// schema: of draft 7, if it does not name another. The errors show the name.
//
// The Validate of cnab-go is not used: its library accepts a property that only
// a nested object declares (GO-2026-6941).
func validateValue(name string, schema *definition.Schema, value any) error {
	schemaJSON, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("definition: %w", err)
	}
	schemaDocument, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return fmt.Errorf("definition: %w", err)
	}

	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	compiler.AssertFormat()
	compiler.AssertContent()
	compiler.UseLoader(refusingSchemaLoader{})
	schemaURL := "definition:///" + url.PathEscape(name)
	if err := compiler.AddResource(schemaURL, schemaDocument); err != nil {
		return fmt.Errorf("definition: %w", err)
	}
	compiledSchema, err := compiler.Compile(schemaURL)
	if err != nil {
		return fmt.Errorf("definition: %w", err)
	}

	valueJSON, err := json.Marshal(value)
	if err != nil {
		return err
	}
	valueDocument, err := jsonschema.UnmarshalJSON(bytes.NewReader(valueJSON))
	if err != nil {
		return err
	}
	return compiledSchema.Validate(valueDocument)
}

// refusingSchemaLoader refuses the $ref of a definition to another document. A
// bundle comes from a registry, and the loader of the library would read the
// files of this machine for it.
type refusingSchemaLoader struct{}

func (refusingSchemaLoader) Load(schemaURL string) (any, error) {
	return nil, fmt.Errorf("a definition cannot refer to another schema: %s", schemaURL)
}
