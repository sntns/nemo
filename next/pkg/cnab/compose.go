package cnab

// ComposeSchemaVersion is the version of ComposeExtension that nemo writes.
const ComposeSchemaVersion = "1.0.0"

// ComposeExtension has the compose documents that the installer deploys. A
// bundle must not require it: see CheckRequiredExtensions.
var ComposeExtension = Extension[Compose]{
	Key:    "io.nemo.compose",
	Schema: "io.nemo.compose.schema.json",
}

// Compose is the content of ComposeExtension.
type Compose struct {
	SchemaVersion string `json:"schemaVersion"`
	// Documents are merged in this order, as docker compose does for several -f.
	Documents []ComposeDocument `json:"compose"`
}

// ComposeDocument is one compose document.
type ComposeDocument struct {
	// Name is the name of the file, for the errors.
	Name   string         `json:"name,omitempty"`
	Config map[string]any `json:"config"`
}
