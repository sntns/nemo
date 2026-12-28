package s3

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// Config has the settings that the URL of a location gives.
type Config struct {
	Bucket       string
	Prefix       string
	Region       string
	Endpoint     string
	Profile      string
	UsePathStyle bool
}

// ParseConfig parses the URL of a location. It returns an error for an unknown
// setting, and for credentials.
func ParseConfig(location records.Location) (Config, error) {
	if location.URL == nil || location.URL.Host == "" {
		return Config{}, errdefs.Errorf(errdefs.ErrInvalid, "invalid location: expected s3://BUCKET/PREFIX")
	}
	config := Config{
		Bucket: location.URL.Host,
		Prefix: strings.Trim(location.URL.Path, "/"),
	}
	settings, err := url.ParseQuery(location.URL.RawQuery)
	if err != nil {
		return Config{}, errdefs.Errorf(errdefs.ErrInvalid, "the settings after ? cannot be read: write them as name=value, with & between them")
	}
	for name, values := range settings {
		value := values[len(values)-1]
		switch name {
		case "region":
			config.Region = value
		case "endpoint":
			if err := validateEndpoint(value); err != nil {
				return Config{}, err
			}
			config.Endpoint = value
		case "profile":
			config.Profile = value
		case "use_path_style":
			usePathStyle, err := strconv.ParseBool(value)
			if err != nil {
				return Config{}, errdefs.Errorf(errdefs.ErrInvalid, "use_path_style: %w", err)
			}
			config.UsePathStyle = usePathStyle
		case "access_key", "secret_key", "token", "session_token":
			return Config{}, errdefs.Errorf(errdefs.ErrInvalid, "credentials are not allowed in the location, give them in the environment")
		default:
			return Config{}, errdefs.Errorf(errdefs.ErrInvalid, "unknown setting %q: expected region, endpoint, profile or use_path_style", name)
		}
	}
	return config, nil
}

// validateEndpoint returns an error that never shows the endpoint, because it may contain a
// password.
func validateEndpoint(endpoint string) error {
	endpointURL, err := url.Parse(endpoint)
	if err != nil || endpointURL.Host == "" || (endpointURL.Scheme != "https" && endpointURL.Scheme != "http") {
		return errdefs.Errorf(errdefs.ErrInvalid, "endpoint: expected a URL such as https://s3.example.com")
	}
	if endpointURL.User != nil {
		return errdefs.Errorf(errdefs.ErrInvalid, "endpoint: credentials are not allowed in the location, give them in the environment")
	}
	return nil
}
