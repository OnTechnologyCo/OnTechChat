//go:build !windows

package server

type pcHostMetrics struct {
	DiskDrive   string `json:"disk_drive,omitempty"`
	DiskFreeGB  int64  `json:"disk_free_gb,omitempty"`
	DiskTotalGB int64  `json:"disk_total_gb,omitempty"`
	MemTotalMB  int64  `json:"mem_total_mb,omitempty"`
	MemAvailMB  int64  `json:"mem_avail_mb,omitempty"`
	MemUsedPct  uint32 `json:"mem_used_pct,omitempty"`
}

func collectPCHostMetrics(string) pcHostMetrics {
	return pcHostMetrics{}
}
