//go:build linux

package sysmetrics

import (
	"net"
	"os"
	"strconv"
	"strings"

	gopsnet "github.com/shirou/gopsutil/v4/net"
)

// sampleNetNICs 采集 Linux 网卡的累计收发字节数与链路速率（/sys/class/net/<iface>/speed，单位 Mb/s）。
// 收集已启用、非回环网卡；虚拟网卡（如容器 veth）无法读取链路速率时 SpeedBps 为 0，
// 不参与带宽利用率计算，但累计字节仍用于计算收发速率。
func sampleNetNICs() []NetNIC {
	counters, err := gopsnet.IOCounters(true)
	if err != nil || len(counters) == 0 {
		return nil
	}
	active := make(map[string]bool)
	interfacesOK := false
	if ifaces, err := net.Interfaces(); err == nil {
		interfacesOK = true
		for _, ifi := range ifaces {
			if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
				continue
			}
			active[ifi.Name] = true
		}
	}

	nics := make([]NetNIC, 0, len(counters))
	for _, c := range counters {
		if interfacesOK && !active[c.Name] {
			continue
		}
		if c.Name == "lo" {
			continue
		}
		var speedBps uint64
		if mbps, ok := readLinkSpeedMbps(c.Name); ok {
			speedBps = uint64(mbps) * 1_000_000
		}
		nics = append(nics, NetNIC{
			Name:     c.Name,
			RxBytes:  c.BytesRecv,
			TxBytes:  c.BytesSent,
			SpeedBps: speedBps,
		})
	}
	return nics
}

func readLinkSpeedMbps(name string) (int64, bool) {
	data, err := os.ReadFile("/sys/class/net/" + name + "/speed")
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}
