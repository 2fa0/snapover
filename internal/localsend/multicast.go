package localsend

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/2fa0/snapover/internal/lan"
	"golang.org/x/net/ipv4"
)

func (s *Service) startMulticast(ctx context.Context) {
	groupIP := net.ParseIP(MulticastAddr)
	if groupIP == nil {
		return
	}
	groupAddr := &net.UDPAddr{IP: groupIP, Port: DefaultPort}

	lc := net.ListenConfig{Control: reusePortControl}
	rawConn, err := lc.ListenPacket(ctx, "udp4", fmt.Sprintf(":%d", DefaultPort))
	if err != nil {
		// Even if listening on UDP 53317 fails (e.g. port locked by another app),
		// we can still broadcast announcements and let peers call our /register endpoint.
		s.logWarn("LocalSend 组播监听失败，仅启用主动广播", "err", err)
		return
	}

	pc := ipv4.NewPacketConn(rawConn)
	read, err := multicastReader(rawConn.(*net.UDPConn), pc, groupIP)
	if err != nil {
		_ = rawConn.Close()
		s.logWarn("无法识别 LocalSend 组播的接收网卡", "err", err)
		return
	}
	joined := s.joinPhysicalMulticast(pc, groupAddr, nil)
	if len(joined) == 0 {
		s.logWarn("LocalSend 暂无可用物理网卡加入组播，将在后台重试")
	}

	s.multicastMu.Lock()
	if ctx.Err() != nil {
		s.multicastMu.Unlock()
		_ = rawConn.Close()
		return
	}
	s.multicastPC = pc
	s.multicastGroup = groupAddr
	s.multicastJoined = joined
	s.multicastMu.Unlock()

	go func() {
		<-ctx.Done()
		s.multicastMu.Lock()
		if s.multicastPC == pc {
			s.multicastPC = nil
			s.multicastGroup = nil
			s.multicastJoined = nil
		}
		_ = rawConn.Close()
		s.multicastMu.Unlock()
	}()

	go func() {
		buf := make([]byte, 8192)
		for {
			n, index, src, err := read(buf)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(200 * time.Millisecond)
				continue
			}
			var msg MulticastMessage
			if err := json.Unmarshal(buf[:n], &msg); err != nil {
				continue
			}
			if msg.Fingerprint == "" || msg.Fingerprint == s.fingerprint {
				continue
			}
			if src == nil || src.IP == nil {
				continue
			}
			ip := src.IP.To4()
			if ip == nil || !physicalMulticastSource(index, ip) {
				continue
			}
			if msg.Port <= 0 {
				msg.Port = DefaultPort
			}
			if msg.Protocol == "" {
				msg.Protocol = "https"
			}
			peer := Peer{
				Info: DeviceInfo{
					Alias:       msg.Alias,
					Version:     msg.Version,
					DeviceModel: msg.DeviceModel,
					DeviceType:  msg.DeviceType,
					Fingerprint: msg.Fingerprint,
					Port:        msg.Port,
					Protocol:    msg.Protocol,
					Download:    msg.Download,
				},
				IP:       ip.String(),
				LastSeen: time.Now(),
			}
			if s.upsertPeer(ctx, peer) && msg.Announce {
				s.queueAnnouncementReply(ctx, peer)
			}
		}
	}()
}

type readMulticast func([]byte) (int, int, *net.UDPAddr, error)

func (s *Service) joinPhysicalMulticast(pc *ipv4.PacketConn, groupAddr *net.UDPAddr, alreadyJoined map[string]bool) map[string]bool {
	ifaces := physicalMulticastInterfaces()
	if len(ifaces) == 0 {
		return nil
	}
	joined := make(map[string]bool, len(ifaces))
	for _, iface := range ifaces {
		key := fmt.Sprintf("%d:%s", iface.Index, iface.Name)
		if alreadyJoined[key] {
			joined[key] = true
			continue
		}
		if err := pc.JoinGroup(&iface, groupAddr); err != nil {
			s.logWarn("LocalSend 加入组播网卡失败", "iface", iface.Name, "err", err)
			continue
		}
		joined[key] = true
	}
	return joined
}

func (s *Service) rejoinMulticast() {
	if !s.Running() {
		return
	}
	s.multicastMu.Lock()
	defer s.multicastMu.Unlock()
	if s.multicastPC == nil || s.multicastGroup == nil {
		return
	}
	s.multicastJoined = s.joinPhysicalMulticast(s.multicastPC, s.multicastGroup, s.multicastJoined)
}

func physicalMulticastInterfaces() []net.Interface {
	ifaces, _ := net.Interfaces()
	names := make(map[string]bool)
	for _, addr := range lan.IPv4() {
		if !addr.Virtual {
			names[addr.Name] = true
		}
	}
	var physical []net.Interface
	for _, iface := range ifaces {
		if names[iface.Name] && iface.Flags&net.FlagMulticast != 0 {
			physical = append(physical, iface)
		}
	}
	return physical
}

func physicalMulticastSource(index int, ip net.IP) bool {
	if index <= 0 {
		return false
	}
	iface, err := net.InterfaceByIndex(index)
	if err != nil {
		return false
	}
	for _, addr := range lan.IPv4() {
		if addr.Name == iface.Name && !addr.Virtual && addr.Net != nil && addr.Net.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Service) sendMulticast(announce bool) {
	if !s.Running() {
		return
	}
	info := s.SelfInfo()
	msg := MulticastMessage{
		Alias:       info.Alias,
		Version:     info.Version,
		DeviceModel: info.DeviceModel,
		DeviceType:  info.DeviceType,
		Fingerprint: info.Fingerprint,
		Port:        info.Port,
		Protocol:    info.Protocol,
		Download:    info.Download,
		Announce:    announce,
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}
	dst := &net.UDPAddr{IP: net.ParseIP(MulticastAddr), Port: DefaultPort}
	raw, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return
	}
	defer raw.Close()
	pc := ipv4.NewPacketConn(raw)
	for _, iface := range physicalMulticastInterfaces() {
		if pc.SetMulticastInterface(&iface) == nil {
			_, _ = pc.WriteTo(payload, nil, dst)
		}
	}
}

func (s *Service) queueAnnouncementReply(ctx context.Context, peer Peer) {
	select {
	case s.discoveryReplies <- struct{}{}:
		go func() {
			defer func() { <-s.discoveryReplies }()
			rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if err := s.registerWithPeer(rctx, peer); err != nil && ctx.Err() == nil {
				s.sendMulticast(false)
			}
		}()
	default:
	}
}
