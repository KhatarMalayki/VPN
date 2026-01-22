//go:build windows

package main

import (
	"fmt"
	"net"
	"os/exec"
)

func configureInterfaceAndRoutes(tun TunDevice, overlayIP string, subnets []string) error {
	// Assign overlay IP as /32 on the Wintun interface
	cmd := exec.Command("netsh", "interface", "ip", "set", "address", fmt.Sprintf("name=%s", tun.Name()), "static", overlayIP, "255.255.255.255")
	if err := cmd.Run(); err != nil {
		return err
	}
	for _, cidr := range subnets {
		ip, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			continue
		}
		mask := net.IP(ipnet.Mask)
		cmd := exec.Command("route", "ADD", ip.String(), "MASK", mask.String(), overlayIP)
		_ = cmd.Run()
	}
	return nil
}
