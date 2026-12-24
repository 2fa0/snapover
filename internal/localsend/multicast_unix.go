//go:build !windows

package localsend

import (
	"net"
	"syscall"

	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"
)

func reusePortControl(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	})
}

func multicastReader(_ *net.UDPConn, pc *ipv4.PacketConn, group net.IP) (readMulticast, error) {
	if err := pc.SetControlMessage(ipv4.FlagInterface|ipv4.FlagDst, true); err != nil {
		return nil, err
	}
	return func(buf []byte) (int, int, *net.UDPAddr, error) {
		n, info, source, err := pc.ReadFrom(buf)
		if err != nil || info == nil || !info.Dst.Equal(group) {
			return n, 0, nil, err
		}
		src, _ := source.(*net.UDPAddr)
		return n, info.IfIndex, src, nil
	}, nil
}
