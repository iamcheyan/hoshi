package tabs

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func tabProcessSnapshot() []tabProcessInfo {
	entries, _ := os.ReadDir("/proc")
	processes := make([]tabProcessInfo, 0, len(entries))
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		if proc, ok := readTabProcess(pid); ok {
			processes = append(processes, proc)
		}
	}
	return processes
}

func killTabProcess(proc tabProcessInfo) {
	// Bind the signal to a process handle before checking its birth identity.
	// This closes the PID-reuse race between checking /proc and signalling.
	fd, err := unix.PidfdOpen(proc.pid, 0)
	if err == nil {
		defer unix.Close(fd)
		if current, ok := readTabProcess(proc.pid); ok && current.birth == proc.birth {
			_ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
		}
		return
	}
	// Kernels before 5.3 have no pidfd support. Recheck immediately before
	// signalling; never fall back on permission or resource exhaustion errors.
	if err == unix.ENOSYS {
		if current, ok := readTabProcess(proc.pid); ok && current.birth == proc.birth {
			_ = unix.Kill(proc.pid, unix.SIGKILL)
		}
	}
}

func readTabProcess(pid int) (tabProcessInfo, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return tabProcessInfo{}, false
	}
	// comm may contain spaces and parentheses; the remaining fields start at 3.
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return tabProcessInfo{}, false
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return tabProcessInfo{}, false
	}
	parent, _ := strconv.Atoi(fields[1])
	session, _ := strconv.Atoi(fields[3])
	return tabProcessInfo{pid: pid, parent: parent, session: session, birth: fields[19]}, true
}
