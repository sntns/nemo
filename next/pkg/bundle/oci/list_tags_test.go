package oci

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestListTagsErrors(t *testing.T) {
	bench := newTestBench(t)
	for _, repository := range []string{bench.registryAddress + "/shop/unknown", bench.layoutAddress("nowhere")} {
		_, err := bench.ListTags(t.Context(), repository)
		if !errors.Is(err, errdefs.ErrNotFound) || !strings.HasPrefix(err.Error(), repository+": ") {
			t.Errorf("%s: expected errdefs.ErrNotFound for the repository, got %v", repository, err)
		}
	}
}
