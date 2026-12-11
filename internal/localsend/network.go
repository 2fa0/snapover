package localsend

import (
	"net"

	"github.com/2fa0/snapover/internal/lan"
)

// LocalSend discovery and transfer share the same physical IPv4 subnet policy.
func physicalAddr(local, remote net.IP, addrs []lan.Addr) net.IP {
	for _, addr := range addrs {
		if !addr.Virtual && (local == nil || local.Equal(addr.IP)) &&
			addr.Net != nil && addr.Net.Contains(remote) {
			return addr.IP
		}
	}
	return nil
}

type physicalListener struct {
	net.Listener
	allowLoopback bool
}

func (l physicalListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		local, remote := lan.LocalIP(conn), lan.RemoteIP(conn)
		if physicalAddr(local, remote, lan.IPv4()) != nil ||
			(l.allowLoopback && local.IsLoopback() && remote.IsLoopback()) {
			return conn, nil
		}
		_ = conn.Close()
	}
}
