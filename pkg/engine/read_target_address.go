package engine

import (
	"net/url"

	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/target"
)

// readTargetAddress returns the address of the target for the records. It is empty if the
// orchestrator does not say it.
func (s *stackSession) readTargetAddress() (target.Address, error) {
	addressReader, hasAddress := s.orchestrator.(orchestrator.AddressReader)
	if !hasAddress {
		return target.Address{}, nil
	}
	address, err := addressReader.ReadAddress()
	if err != nil {
		return target.Address{}, err
	}
	address.Host = removeSecrets(address.Host)
	return address, nil
}

// removeSecrets returns the address of a Docker with only what finds it: a password or a token
// can be in the rest. It is empty for an address of an unknown form.
func removeSecrets(host string) string {
	hostURL, err := url.Parse(host)
	if err != nil {
		return ""
	}
	switch hostURL.Scheme {
	case "tcp", "http", "https":
		return (&url.URL{Scheme: hostURL.Scheme, Host: hostURL.Host}).String()

	case "ssh":
		addressURL := url.URL{Scheme: hostURL.Scheme, Host: hostURL.Host, Path: hostURL.Path}
		if hostURL.User.Username() != "" {
			addressURL.User = url.User(hostURL.User.Username())
		}
		return addressURL.String()

	case "unix", "npipe":
		return hostURL.Scheme + "://" + hostURL.Path

	default:
		return ""
	}
}
