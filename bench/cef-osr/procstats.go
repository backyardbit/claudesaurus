package main

/*
#include <libproc.h>
#include <mach/mach_time.h>
#include <sys/resource.h>
#include <sys/sysctl.h>
#include <unistd.h>

// Start time of this process, in microseconds since the Unix epoch.
static long long self_start_us(void) {
	struct kinfo_proc kp;
	size_t len = sizeof(kp);
	int mib[4] = {CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()};
	if (sysctl(mib, 4, &kp, &len, NULL, 0) != 0) return 0;
	return (long long)kp.kp_proc.p_starttime.tv_sec * 1000000LL + kp.kp_proc.p_starttime.tv_usec;
}

// Children of ppid; returns their count.
static int child_pids(int ppid, int* out, int max) {
	int n = proc_listpids(PROC_PPID_ONLY, (uint32_t)ppid, out, max * (int)sizeof(int));
	return n <= 0 ? 0 : n / (int)sizeof(int);
}

// CPU time in nanoseconds and resident bytes of one process.
static int pid_usage(int pid, unsigned long long* cpu_ns, unsigned long long* rss, unsigned long long* footprint) {
	struct rusage_info_v2 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V2, (rusage_info_t*)&ri) != 0) return -1;
	mach_timebase_info_data_t tb;
	mach_timebase_info(&tb);
	// On Apple Silicon these times are in Mach absolute time units.
	*cpu_ns = (ri.ri_user_time + ri.ri_system_time) * tb.numer / tb.denom;
	*rss = ri.ri_resident_size;
	*footprint = ri.ri_phys_footprint;
	return 0;
}
*/
import "C"

import (
	"os"
	"time"
)

func processStart() time.Time {
	us := int64(C.self_start_us())
	return time.UnixMicro(us)
}

// treePids returns this process and all its descendants.
func treePids() []int {
	pids := []int{os.Getpid()}
	buf := make([]C.int, 512)
	for i := 0; i < len(pids); i++ {
		n := int(C.child_pids(C.int(pids[i]), &buf[0], C.int(len(buf))))
		for _, p := range buf[:n] {
			if p > 0 {
				pids = append(pids, int(p))
			}
		}
	}
	return pids
}

type usage struct {
	cpuNs map[int]uint64
	rss   uint64
	// footprint is what Activity Monitor calls Memory: private, dirty pages,
	// without the shared framework pages that RSS counts once per process.
	footprint uint64
	procs     int
}

func treeUsage() usage {
	u := usage{cpuNs: map[int]uint64{}}
	for _, pid := range treePids() {
		var cpu, rss, fp C.ulonglong
		if C.pid_usage(C.int(pid), &cpu, &rss, &fp) == 0 {
			u.footprint += uint64(fp)
			u.cpuNs[pid] = uint64(cpu)
			u.rss += uint64(rss)
			u.procs++
		}
	}
	return u
}

// cpuPercent is the CPU used by the tree between two samples, as a percentage
// of one core. Processes that started in between count from zero.
func cpuPercent(a, b usage, elapsed time.Duration) float64 {
	var ns uint64
	for pid, end := range b.cpuNs {
		start := a.cpuNs[pid]
		if end > start {
			ns += end - start
		}
	}
	return float64(ns) / float64(elapsed.Nanoseconds()) * 100
}
