package cnab

import (
	"errors"
	"fmt"
)

// CheckOverride returns an error if an override changes the image of a service,
// or adds a service. The images of a bundle are those that it was built with.
func (compose Compose) CheckOverride(override string) error {
	document, err := parseOverride(override)
	if err != nil {
		return err
	}

	isBundleService := map[string]bool{}
	for _, composeDocument := range compose.Documents {
		services, ok := composeDocument.Config["services"].(map[string]any)
		if !ok {
			continue
		}
		for serviceName := range services {
			isBundleService[serviceName] = true
		}
	}

	var overrideErrors []error
	for _, service := range listMappingEntries(findMappingValue(document, "services")) {
		if !isBundleService[service.key] {
			overrideErrors = append(overrideErrors, fmt.Errorf("override: services.%s is not a service of the bundle: an override cannot add a service", service.key))
			continue
		}
		for _, key := range []string{"image", "build"} {
			if findMappingValue(service.value, key) != nil {
				overrideErrors = append(overrideErrors, fmt.Errorf("override: services.%s.%s: an override cannot change the images of the bundle", service.key, key))
			}
		}
	}
	return errors.Join(overrideErrors...)
}
