//go:build hc03

package worker

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"my-clan-wars/services"
)

func init() {
	recordBrokerPeak = func(t *testing.T, r *services.HCRecord) {
		var creation, exit, kernel, user windows.Filetime
		if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
			t.Fatal(err)
		}
		// CPU durations are 100 ns ticks, not absolute Windows timestamps.
		ticks := func(v windows.Filetime) int64 { return int64(v.HighDateTime)<<32 | int64(v.LowDateTime) }
		r.Point("process_cpu_ns", 100*(ticks(kernel)+ticks(user)))
		// PROCESS_MEMORY_COUNTERS contains two DWORDs and eight SIZE_Ts.
		var counters struct {
			Size, Faults   uint32
			PeakWorkingSet uintptr
			Rest           [7]uintptr
		}
		counters.Size = uint32(unsafe.Sizeof(counters))
		read := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
		ok, _, err := read.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size))
		if ok == 0 {
			t.Fatal(err)
		}
		r.Point("peak_working_set_bytes", int64(counters.PeakWorkingSet))
	}
}
