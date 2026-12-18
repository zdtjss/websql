//go:build windows

package sysmetrics

import (
	"net"

	"golang.org/x/sys/windows"
)

// sampleNetNICs 采集 Windows 网卡的累计收发字节数与链路速率（GetIfEntry2Ex）。
// 仅收集运行中（OperStatus=Up）、非回环且链路速率大于 0 的网卡。
func sampleNetNICs() []NetNIC {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	nics := make([]NetNIC, 0, len(ifaces))
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagLoopback != 0 || ifi.Flags&net.FlagUp == 0 {
			continue
		}
		var row windows.MibIfRow2
		row.InterfaceIndex = uint32(ifi.Index)
		if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
			continue
		}
		if row.OperStatus != windows.IfOperStatusUp {
			continue
		}
		speed := row.ReceiveLinkSpeed
		if speed == 0 {
			speed = row.TransmitLinkSpeed
		}
		if speed == 0 {
			continue
		}
		nics = append(nics, NetNIC{
			Name:     ifi.Name,
			RxBytes:  row.InOctets,
			TxBytes:  row.OutOctets,
			SpeedBps: speed,
		})
	}
	return nics
}
