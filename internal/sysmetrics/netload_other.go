//go:build !linux && !windows

package sysmetrics

// sampleNetNICs 当前平台暂不支持读取网卡链路速率，返回空列表（对应指标为 null）。
func sampleNetNICs() []NetNIC {
	return nil
}
