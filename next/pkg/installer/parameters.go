package installer

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/sntns/nemo/next/internal/decode"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/target"
)

// DefaultTimeout is the time that an action has without the parameter
// nemo-timeout.
const DefaultTimeout = 5 * time.Minute

// nemoParameters are the parameters that nemo adds to the bundles that it builds.
type nemoParameters struct {
	orchestratorName string
	timeout          time.Duration
	override         string
	networks         map[string]contract.Network
	volumes          map[string]contract.Volume
	volumeTypes      map[string]target.VolumeType
	logins           Logins
}

func (operation Operation) readNemoParameters() (nemoParameters, error) {
	parameters := nemoParameters{
		orchestratorName: operation.getTextParameter(contract.ParameterOrchestrator),
		override:         operation.getTextParameter(contract.ParameterOverride),
		timeout:          DefaultTimeout,
	}
	if parameters.orchestratorName == "" {
		return nemoParameters{}, fmt.Errorf("parameter %s is required: it gives the orchestrator of the target", contract.ParameterOrchestrator)
	}

	timeoutText := operation.getTextParameter(contract.ParameterTimeout)
	if timeoutText != "" {
		timeout, err := time.ParseDuration(timeoutText)
		if err != nil || timeout <= 0 {
			return nemoParameters{}, fmt.Errorf("parameter %s: %s is not a valid duration, such as 5m or 90s", contract.ParameterTimeout, timeoutText)
		}
		parameters.timeout = timeout
	}

	if err := operation.decodeJSONParameter(contract.ParameterNetworks, &parameters.networks); err != nil {
		return nemoParameters{}, fmt.Errorf("parameter %s: %w", contract.ParameterNetworks, err)
	}
	if err := operation.decodeJSONParameter(contract.ParameterVolumes, &parameters.volumes); err != nil {
		return nemoParameters{}, fmt.Errorf("parameter %s: %w", contract.ParameterVolumes, err)
	}
	if err := operation.decodeJSONParameter(contract.ParameterVolumeTypes, &parameters.volumeTypes); err != nil {
		return nemoParameters{}, fmt.Errorf("parameter %s: %w", contract.ParameterVolumeTypes, err)
	}
	if err := operation.decodeJSONParameter(contract.ParameterRegistryAuth, &parameters.logins); err != nil {
		// The error is not shown, because it may contain a login.
		return nemoParameters{}, fmt.Errorf("parameter %s is not a JSON object of registry logins", contract.ParameterRegistryAuth)
	}
	return parameters, nil
}

// getTextParameter returns a parameter that is a text. It is empty if it was not
// given.
func (operation Operation) getTextParameter(name string) string {
	text, _ := operation.Parameters[name].(string)
	return text
}

// decodeJSONParameter decodes a parameter into value. The parameter is an object,
// or a text that has the JSON of one. If the parameter is empty or was not given,
// value does not change.
func (operation Operation) decodeJSONParameter(name string, value any) error {
	parameter := operation.Parameters[name]
	if parameter == nil {
		return nil
	}
	text, ok := parameter.(string)
	if !ok {
		return decode.Strict(parameter, value)
	}
	if text == "" {
		return nil
	}
	return decode.Strict(json.RawMessage(text), value)
}
