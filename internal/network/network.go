package network

import (
	"fmt"
	"net"
	"time"

	"go.uber.org/zap"
)

// Checker handles network connectivity checks
type Checker struct {
	allowedNetworks []*net.IPNet
	nasIP           net.IP
	logger          *zap.Logger
}

// NewChecker creates a new network checker
func NewChecker(allowedNetworks []string, nasIP string, logger *zap.Logger) (*Checker, error) {
	c := &Checker{
		logger: logger,
	}

	// Parse allowed networks
	for _, cidr := range allowedNetworks {
		_, ipNet, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, fmt.Errorf("parsing CIDR %s: %w", cidr, err)
		}
		c.allowedNetworks = append(c.allowedNetworks, ipNet)
	}

	// Parse NAS IP if provided
	if nasIP != "" {
		c.nasIP = net.ParseIP(nasIP)
		if c.nasIP == nil {
			return nil, fmt.Errorf("invalid NAS IP: %s", nasIP)
		}
	}

	return c, nil
}

// IsOnAllowedNetwork checks if the current machine is on an allowed network
func (c *Checker) IsOnAllowedNetwork() (bool, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return false, fmt.Errorf("getting interfaces: %w", err)
	}

	for _, iface := range interfaces {
		// Skip loopback and down interfaces
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			if ip == nil || ip.IsLoopback() {
				continue
			}

			// Check IPv4 only
			ip = ip.To4()
			if ip == nil {
				continue
			}

			// Check if this IP is in any allowed network
			for _, network := range c.allowedNetworks {
				if network.Contains(ip) {
					c.logger.Debug("found IP on allowed network",
						zap.String("interface", iface.Name),
						zap.String("ip", ip.String()),
						zap.String("network", network.String()))
					return true, nil
				}
			}
		}
	}

	return false, nil
}

// CanReachNAS checks if the NAS is reachable
func (c *Checker) CanReachNAS(port int) bool {
	if c.nasIP == nil {
		return true // No NAS IP configured, assume reachable
	}

	addr := fmt.Sprintf("%s:%d", c.nasIP.String(), port)
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		c.logger.Debug("cannot reach NAS", zap.String("addr", addr), zap.Error(err))
		return false
	}
	conn.Close()
	return true
}

// GetLocalIPs returns all local IP addresses
func (c *Checker) GetLocalIPs() ([]string, error) {
	var ips []string

	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}

			if ip != nil && !ip.IsLoopback() {
				if ip4 := ip.To4(); ip4 != nil {
					ips = append(ips, ip4.String())
				}
			}
		}
	}

	return ips, nil
}

// Status represents the current network status
type Status struct {
	OnAllowedNetwork bool     `json:"on_allowed_network"`
	LocalIPs         []string `json:"local_ips"`
	NASReachable     bool     `json:"nas_reachable"`
	AllowedNetworks  []string `json:"allowed_networks"`
}

// GetStatus returns the current network status
func (c *Checker) GetStatus() (*Status, error) {
	status := &Status{}

	var err error
	status.OnAllowedNetwork, err = c.IsOnAllowedNetwork()
	if err != nil {
		return nil, err
	}

	status.LocalIPs, _ = c.GetLocalIPs()
	status.NASReachable = c.CanReachNAS(22000) // Syncthing default port

	for _, net := range c.allowedNetworks {
		status.AllowedNetworks = append(status.AllowedNetworks, net.String())
	}

	return status, nil
}
