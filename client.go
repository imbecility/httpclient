package httpclient

import (
	"errors"
	"fmt"
	"net/http"

	tlsclient "github.com/bogdanfinn/tls-client"
)

// NetworkMode defines the IP protocol version preference for network connections.
type NetworkMode string

const (
	// NetworkModeAuto specifies that the client should automatically select the IP protocol version.
	NetworkModeAuto NetworkMode = ""
	// NetworkModeIPv4 restricts the client to IPv4 connections only.
	NetworkModeIPv4 NetworkMode = "ipv4"
	// NetworkModeIPv6 restricts the client to IPv6 connections only.
	NetworkModeIPv6 NetworkMode = "ipv6"
)

// ClientSettings encapsulates the configuration parameters for initializing an HTTP client.
type ClientSettings struct {
	MaxTimeoutSeconds int
	TargetURL         string
	StrictSSL         bool
	NetMode           NetworkMode
	ProxyURI          string
	Retry             RetryConfig
}

// NewHttpClient returns a configured HTTP client initialized with TLS-evasion capabilities,
// header rotation, and automatic retries based on the provided settings.
func NewHttpClient(s ClientSettings) (*http.Client, error) {
	if s.MaxTimeoutSeconds <= 0 {
		return nil, errors.New("MaxTimeoutSeconds must be > 0")
	}

	jar := tlsclient.NewCookieJar()

	options := []tlsclient.HttpClientOption{
		// set the timeout only here
		// don’t use http.Client.Timeout to avoid double triggering
		tlsclient.WithTimeoutSeconds(s.MaxTimeoutSeconds),
		tlsclient.WithClientProfile(GetLatestChrome()),
		tlsclient.WithRandomTLSExtensionOrder(),
		tlsclient.WithCookieJar(jar),
		tlsclient.WithProtocolRacing(),
	}

	switch s.NetMode {
	case NetworkModeIPv4:
		options = append(options, tlsclient.WithDisableIPV6())
	case NetworkModeIPv6:
		options = append(options, tlsclient.WithDisableIPV4())
	case NetworkModeAuto:
		// nothing
	default:
		return nil, fmt.Errorf("unknown network mode: %q", s.NetMode)
	}

	if !s.StrictSSL {
		options = append(options, tlsclient.WithInsecureSkipVerify())
	}
	if s.ProxyURI != "" {
		options = append(options, tlsclient.WithProxyUrl(s.ProxyURI))
	}

	inner, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(), options...)
	if err != nil {
		return nil, fmt.Errorf("create tls client: %w", err)
	}

	// transport layers (internal -> external):
	// tlsTransport -> retryTransport
	var transport http.RoundTripper = &tlsTransport{inner: inner, gen: uaGen}

	if s.Retry.MaxAttempts > 0 {
		transport = &retryTransport{inner: transport, config: s.Retry}
	}

	return &http.Client{Transport: transport}, nil
}
