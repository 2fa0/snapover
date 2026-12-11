//go:build windows

package localsend

import (
	"encoding/binary"
	"net"
	"syscall"
	"unsafe"

	"golang.org/x/net/ipv4"
	"golang.org/x/sys/windows"
)

func reusePortControl(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		_ = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
	})
}

func multicastReader(conn *net.UDPConn, _ *ipv4.PacketConn, group net.IP) (readMulticast, error) {
	// x/net/ipv4 does not expose receive packet metadata on Windows.
	socket, err := conn.SyscallConn()
	if err != nil {
		return nil, err
	}
	var optionErr error
	if err := socket.Control(func(fd uintptr) {
		optionErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, windows.IP_PKTINFO, 1)
	}); err != nil {
		return nil, err
	}
	if optionErr != nil {
		return nil, optionErr
	}
	var control [64]byte
	return func(buf []byte) (int, int, *net.UDPAddr, error) {
		n, controlLen, _, src, err := conn.ReadMsgUDP(buf, control[:])
		if err != nil {
			return n, 0, nil, err
		}
		return n, multicastInterfaceIndex(control[:controlLen], group), src, nil
	}, nil
}

func multicastInterfaceIndex(control []byte, group net.IP) int {
	// IP_PKTINFO is the only enabled ancillary message on this socket.
	const headerSize = int(unsafe.Sizeof(windows.WSACMSGHDR{}))
	const packetSize = int(unsafe.Sizeof(windows.IN_PKTINFO{}))
	const levelOffset = int(unsafe.Offsetof(windows.WSACMSGHDR{}.Level))
	const typeOffset = int(unsafe.Offsetof(windows.WSACMSGHDR{}.Type))
	if len(control) < headerSize+packetSize ||
		binary.NativeEndian.Uint32(control[levelOffset:]) != windows.IPPROTO_IP ||
		binary.NativeEndian.Uint32(control[typeOffset:]) != windows.IP_PKTINFO {
		return 0
	}
	info := control[headerSize : headerSize+packetSize]
	if !net.IP(info[:4]).Equal(group) {
		return 0
	}
	return int(binary.NativeEndian.Uint32(info[4:]))
}
