package system

import (
	"fmt"
	"net"
)

// PortInUse reports whether something already listens on the port.
func PortInUse(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return true
	}
	l.Close()
	return false
}
