package main

import (
	"sort"
	"strings"
	"time"

	"github.com/2fa0/snapover/internal/discovery"
	"github.com/2fa0/snapover/internal/lan"
	"github.com/2fa0/snapover/internal/settings"
)

type segmentRow struct {
	key       string
	label     string
	cidr      string
	meta      string
	tailscale bool
	virtual   bool
	checked   bool
}

func segmentRows(addrs []lan.Addr) []segmentRow {
	type group struct {
		addr lan.Addr
		ips  []string
	}
	order := []string{}
	groups := map[string]*group{}
	var virtual []segmentRow
	for _, addr := range addrs {
		if addr.Virtual {
			ips := []string{addr.IP.String()}
			cidr, meta := segmentParts(addr, ips)
			virtual = append(virtual, segmentRow{
				key:       lan.SegmentKey(addr),
				label:     segmentLabel(addr, ips),
				cidr:      cidr,
				meta:      meta,
				tailscale: lan.TailscaleInterface(addr),
				virtual:   true,
			})
			continue
		}
		key := lan.SegmentKey(addr)
		g, ok := groups[key]
		if !ok {
			groups[key] = &group{addr: addr, ips: []string{addr.IP.String()}}
			order = append(order, key)
			continue
		}
		g.ips = append(g.ips, addr.IP.String())
	}
	sort.Strings(order)
	rows := make([]segmentRow, 0, len(order)+len(virtual))
	for _, key := range order {
		g := groups[key]
		cidr, meta := segmentParts(g.addr, g.ips)
		rows = append(rows, segmentRow{key: key, label: segmentLabel(g.addr, g.ips), cidr: cidr, meta: meta})
	}
	sort.Slice(virtual, func(i, j int) bool { return virtual[i].label < virtual[j].label })
	return append(rows, virtual...)
}

func segmentParts(addr lan.Addr, ips []string) (cidr, meta string) {
	if addr.IP != nil {
		cidr = addr.IP.String()
	}
	if addr.Net != nil {
		cidr = addr.Net.String()
	}
	shown := uniqueIPs(ips)
	meta = addr.Name
	if len(shown) > 0 {
		meta += " · " + strings.Join(shown, "、")
	}
	return cidr, meta
}

func uniqueIPs(ips []string) []string {
	shown := make([]string, 0, len(ips))
	seen := map[string]bool{}
	for _, ip := range ips {
		if ip == "" || ip == "<nil>" || seen[ip] {
			continue
		}
		seen[ip] = true
		shown = append(shown, ip)
	}
	return shown
}

func segmentLabel(addr lan.Addr, ips []string) string {
	cidr, _ := segmentParts(addr, ips)
	shown := uniqueIPs(ips)
	label := cidr + " · " + addr.Name
	if len(shown) > 0 {
		label += " · 本机 " + strings.Join(shown, "、")
	}
	if addr.Virtual {
		label += " · " + virtualConnectionHint(addr)
	}
	return label
}

func virtualConnectionHint(addr lan.Addr) string {
	if lan.TailscaleInterface(addr) {
		return "仅用于 Tailscale 地址连接（需开启），不参与发现"
	}
	return "不用于连接"
}

func (a *app) selection() discovery.Selection {
	if a.cfg == nil {
		return discovery.SelectAll()
	}
	return discovery.Remembered(a.cfg.Values.DiscoveryMode, a.cfg.Values.DiscoveryNets, a.cfg.Values.DiscoverySeen)
}

func (a *app) currentDiscoveryScope() discovery.Scope {
	loaded := a.discoveryScope.Load()
	if loaded == nil {
		return discovery.Scope{All: true}
	}
	return loaded.(discovery.Scope)
}

func (a *app) currentDiscoveryPolicy() discovery.Policy {
	var pol discovery.Policy
	if loaded := a.discoveryPolicy.Load(); loaded != nil {
		pol = loaded.(discovery.Policy)
	} else {
		pol = discovery.Policy{Scope: a.currentDiscoveryScope()}
	}
	if a.engine != nil {
		pol.Pairing = time.Now().Before(a.engine.PairingUntil())
	} else {
		pol.Pairing = false
	}
	return pol
}

func (a *app) storeDiscoveryPolicy() {
	vis := settings.DiscoveryVisibilityAll
	hide := false
	if a.cfg != nil {
		vis = a.cfg.Values.DiscoveryVisibility
		hide = a.cfg.Values.HideBroadcastName
	}
	pairing := a.engine != nil && time.Now().Before(a.engine.PairingUntil())
	a.discoveryPolicy.Store(discovery.Policy{
		Scope:      a.currentDiscoveryScope(),
		HideName:   hide,
		PairedOnly: vis == settings.DiscoveryVisibilityPaired,
		Off:        vis == settings.DiscoveryVisibilityOff,
		Pairing:    pairing,
	})
}

func (a *app) wakeDiscovery() {
	a.storeDiscoveryPolicy()
	pol := a.currentDiscoveryPolicy()
	if pol.Off {
		a.discovered = nil
		a.discoveryMessage = "已停止广播和搜索，仍可手填地址"
	} else if pol.PairedOnly && !pol.Pairing {
		a.discovered = a.pairedDiscovered(a.discovered)
	}
	if a.discoveryWake != nil {
		select {
		case a.discoveryWake <- struct{}{}:
		default:
		}
	}
}

func (a *app) setDiscoveryVisibility(vis string) {
	if a.cfg == nil {
		return
	}
	previous := a.cfg.Values.DiscoveryVisibility
	a.cfg.Values.DiscoveryVisibility = vis
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.DiscoveryVisibility = previous
		a.reportStatusError("保存设置失败")
		return
	}
	a.wakeDiscovery()
	switch vis {
	case settings.DiscoveryVisibilityPaired:
		a.status = "已切换为仅已配对设备可见（停止对外广播）"
	case settings.DiscoveryVisibilityOff:
		a.status = "已停止广播和搜索，仍可手填地址"
	default:
		a.status = "已切换为对所有局域网设备可见"
	}
}

func (a *app) setHideBroadcastName(hide bool) {
	if a.cfg == nil {
		return
	}
	previous := a.cfg.Values.HideBroadcastName
	a.cfg.Values.HideBroadcastName = hide
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values.HideBroadcastName = previous
		a.reportStatusError("保存设置失败")
		return
	}
	a.wakeDiscovery()
	if hide {
		a.status = "已隐藏广播设备名"
	} else {
		a.status = "已显示广播设备名"
	}
}

func (a *app) setDiscovery(sel discovery.Selection) {
	if a.cfg == nil {
		return
	}
	previous := a.cfg.Values
	a.cfg.Values.DiscoveryMode = sel.Mode
	a.cfg.Values.DiscoveryNets = sel.Nets
	a.cfg.Values.DiscoverySeen = sel.Seen
	if err := a.cfg.Save(); err != nil {
		a.cfg.Values = previous
		a.reportStatusError("保存设置失败")
		return
	}
	a.discoveryScope.Store(sel.Scope())
	a.wakeDiscovery()
	switch {
	case sel.All():
		a.status = "已在全部物理网段广播"
	case sel.Stopped():
		a.status = "已停止广播和搜索，仍可手填地址"
	default:
		a.status = "已更新广播网段"
	}
	if a.engine != nil && a.engine.Log != nil {
		a.engine.Log.Info("更新广播网段", "all", sel.All(), "nets", sel.Nets)
	}
	// A saved adapter may be offline, in which case discovery still selects the address.
	if a.webWin != nil && a.webAccess != nil && a.webAccess.Address() != a.webAddress {
		a.openWebAccessQR()
	}
}

func (a *app) syncSegmentChecks(rows []segmentRow, sel discovery.Selection) {
	same := len(a.segments) == len(rows)
	if same {
		for i := range rows {
			if a.segments[i].key != rows[i].key {
				same = false
				break
			}
		}
	}
	if same {
		for i := range rows {
			checked := sel.Scope().Allows(rows[i].key)
			a.segments[i] = rows[i]
			a.segments[i].checked = checked
		}
		return
	}
	next := make([]segmentRow, len(rows))
	copy(next, rows)
	for i := range next {
		next[i].checked = sel.Scope().Allows(next[i].key)
	}
	a.segments = next
}
