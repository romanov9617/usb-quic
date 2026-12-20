// Package config contains application configuration structures.
package config

// TLS holds paths to PEM files, never private key contents.
type TLS struct {
	Cert       string `json:"cert"`
	Key        string `json:"key"`
	CA         string `json:"ca"`
	ClientCA   string `json:"client_ca"`
	CRL        string `json:"crl"`
	ServerName string `json:"server_name"`
	ServerOnly bool   `json:"server_only"`
}

// DefaultTLS selects system roots on clients and requires explicit server policy.
func DefaultTLS() TLS {
	var empty TLS

	return empty
}

// Daemon contains normalized daemon runtime settings.
type Daemon struct {
	BindIPv4       bool   `json:"bind_ipv4"`
	BindIPv6       bool   `json:"bind_ipv6"`
	DeviceMode     bool   `json:"device_mode"`
	Daemonize      bool   `json:"daemonize"`
	Debug          bool   `json:"debug"`
	DevInsecureTLS bool   `json:"dev_insecure_tls"`
	TLS            TLS    `json:"tls"`
	PIDFile        string `json:"pid_file"`
	QUICAddr       string `json:"quic_addr"`
	QUICListen     string `json:"quic_listen"`
	TCPListen      string `json:"tcp_listen"`
	TCPPort        int    `json:"tcp_port"`
	TransportMode  string `json:"transport_mode"`
	Upstream       string `json:"upstream"`
}
