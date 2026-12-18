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
// 仅收集已启用、非回环且链路速率可读的网卡；容器虚拟网卡等无法读取速率时返回空列表，对应指标为 null。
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
		mbps, ok := readLinkSpeedMbps(c.Name)
		if !ok {
			continue
		}
		nics = append(nics, NetNIC{
			Name:     c.Name,
			RxBytes:  c.BytesRecv,
			TxBytes:  c.BytesSent,
			SpeedBps: uint64(mbps) * 1_000_000,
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
