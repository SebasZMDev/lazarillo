//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// lanzarDesligado arranca el programa en una sesión propia, para que siga vivo
// cuando este proceso termine.
func lanzarDesligado(preparar func() *exec.Cmd) error {
	cmd := preparar()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
