package installer

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const digestWeb = "sha256:2222222222222222222222222222222222222222222222222222222222222222"

func TestCleaningArgsAreThoseOfGillClean(t *testing.T) {
	cleaning := Cleaning{
		Repositories: []string{"localhost:5000/ci/app"},
		Keep:         []string{"localhost:5000/ci/app@" + digestWeb},
		Volumes:      []string{"demo_data"},
		VolumeLabels: map[string]string{"io.nemo.stack": "demo"},
	}
	assert.Equal(t, []string{
		"clean", "--repository", "localhost:5000/ci/app", "--keep", "localhost:5000/ci/app@" + digestWeb,
		"--volume", "demo_data", "--volume-label", "io.nemo.stack=demo",
	}, cleaning.Args())
}
