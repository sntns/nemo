package oci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"github.com/sntns/nemo/pkg/errdefs"
)

// findFailedAddress returns the address that an error is about, among those that
// an operation reads or writes. It is the one whose registry has the host of the
// failed request. If the error has no host, it is the first address.
func findFailedAddress(err error, addresses []bundleAddress) bundleAddress {
	failedHost := ""
	var registryError *transport.Error
	var requestError *url.Error
	if errors.As(err, &registryError) && registryError.Request != nil {
		failedHost = registryError.Request.URL.Host
	} else if errors.As(err, &requestError) {
		requestURL, parseError := url.Parse(requestError.URL)
		if parseError == nil {
			failedHost = requestURL.Host
		}
	}
	if failedHost == "" {
		return addresses[0]
	}

	for _, address := range addresses {
		if address.isServedBy(failedHost) {
			return address
		}
	}
	// The host may be the server that gives the tokens of a registry. Its name does
	// not tell which registry, so this is a guess if there are several.
	for _, address := range addresses {
		if address.isInRegistry() {
			return address
		}
	}
	return addresses[0]
}

// describeError adds to an error the address that failed, the kind of the error,
// and what to do.
func describeError(err error, failedAddress bundleAddress) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s: %w", failedAddress.givenAddress, err)
	}
	var registryError *transport.Error
	if errors.As(err, &registryError) && failedAddress.isInRegistry() {
		switch registryError.StatusCode {
		case http.StatusNotFound:
			return errdefs.Errorf(errdefs.ErrNotFound, "%s: not found in the registry (%w)", failedAddress.givenAddress, err)
		case http.StatusUnauthorized, http.StatusForbidden:
			registryDomain := reference.Domain(failedAddress.Reference)
			return errdefs.Errorf(errdefs.ErrPrecondition, "%s: access denied by the registry, log in with docker login %s (%w)", failedAddress.givenAddress, registryDomain, err)
		}
	}
	if failedAddress.isInRegistry() && isRegistryUnavailable(err) {
		return errdefs.Errorf(errdefs.ErrUnavailable, "%s: the registry does not answer (%w)", failedAddress.givenAddress, err)
	}
	return fmt.Errorf("%s: %w", failedAddress.givenAddress, err)
}

// isRegistryUnavailable reports whether nemo could not reach the registry, or whether the
// registry answered that it is broken. A certificate that one of the two refuses is another
// problem: the registry is there.
func isRegistryUnavailable(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var registryError *transport.Error
	if errors.As(err, &registryError) {
		return registryError.StatusCode >= http.StatusInternalServerError
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var requestError *url.Error
	if errors.As(err, &requestError) && requestError.Timeout() {
		return true
	}
	var connectionError *net.OpError
	if errors.As(err, &connectionError) {
		return connectionError.Op != "remote error" // the registry refused the TLS connection
	}
	var nameError *net.DNSError
	return errors.As(err, &nameError)
}
