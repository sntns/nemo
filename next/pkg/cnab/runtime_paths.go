package cnab

const (
	// OutputsDirectory is where the installer writes its outputs, in its
	// container (cnab-spec 101, Outputs).
	OutputsDirectory = "/cnab/app/outputs"
	// RelocationMapPath is where the installer finds the new names of the images
	// of its bundle, if they were copied (cnab-spec 103, Image Relocation).
	RelocationMapPath = "/cnab/app/relocation-mapping.json"
)
