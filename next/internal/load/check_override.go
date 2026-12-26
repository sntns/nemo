package load

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/composefile"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// checkOverride refuses before the plan what gill would refuse during the install, when a
// part of the stack is installed already.
func (b Bundle) checkOverride(ctx context.Context, stackName string) error {
	document, err := composefile.Parse([]byte(b.Override))
	if err != nil {
		return err
	}
	if document == nil {
		return nil
	}

	adviceByPlace := composefile.ListFileReferenceAdvice(document, "write the content of the file in the override")
	if len(adviceByPlace) > 0 {
		firstPlace := slices.Sorted(maps.Keys(adviceByPlace))[0]
		return errdefs.Errorf(errdefs.ErrInvalid, "override: %s: not supported, because the installer cannot read the files of this machine: %s", firstPlace, adviceByPlace[firstPlace])
	}

	variables, err := composefile.ListVariables(document)
	if err != nil {
		return errdefs.Errorf(errdefs.ErrInvalid, "override: %w", err)
	}
	parameterVariables := b.listParameterVariables()
	for _, variable := range variables {
		if !parameterVariables[variable] {
			return errdefs.Errorf(errdefs.ErrInvalid, "override: ${%s}: the bundle has no parameter for this variable. To write a $ that is not a variable, use $$", variable)
		}
	}

	_, err = composefile.LoadProject(ctx, stackName, "", b.Document.Compose.Documents, document)
	if err != nil {
		return errdefs.Errorf(errdefs.ErrInvalid, "override: %w", err)
	}
	return nil
}
