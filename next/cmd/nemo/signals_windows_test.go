//go:build windows

package main

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// newHelperProcessAttributes gives the process a group of its own: Windows interrupts a whole
// group, and the test is not to be in it.
func newHelperProcessAttributes() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// interruptProcess presses Ctrl-Break: Windows gives no Ctrl-C to another group. Go gives
// os.Interrupt to nemo for both.
func interruptProcess(process *os.Process) error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(process.Pid))
}
