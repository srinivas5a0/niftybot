package broker

import (
	"os/exec"
	"syscall"
)

// detach keeps Ctrl-C from killing an in-flight order.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
