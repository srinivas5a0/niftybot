//go:build !windows

package broker

import (
	"os/exec"
	"syscall"
)

// detach keeps Ctrl-C from killing an in-flight order.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
