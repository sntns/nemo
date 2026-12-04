package flags

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstallFlags(t *testing.T) {
	options := NewClientOptions()
	flags := pflag.NewFlagSet("nemo", pflag.ContinueOnError)
	options.InstallFlags(flags)
	assert.Equal(t, "warn", options.LogLevel)

	require.NoError(t, flags.Parse([]string{"--home", "/srv/nemo", "--stack", "staging", "-D", "-l", "info"}))
	assert.Equal(t, ClientOptions{Home: "/srv/nemo", Stack: "staging", Debug: true, LogLevel: "info"}, *options)
}

func TestSetLogLevel(t *testing.T) {
	defer logrus.SetLevel(logrus.GetLevel())
	require.NoError(t, SetLogLevel("debug"))
	assert.Equal(t, logrus.DebugLevel, logrus.GetLevel())
	assert.Error(t, SetLogLevel("loud"))
}
