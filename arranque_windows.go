package main

import (
	"os/exec"
	"syscall"
)

// El sufijo _windows en el nombre hace que Go solo compile este archivo en
// Windows.

// Banderas de CreateProcess de Windows.
const (
	sinConsola      = 0x00000008 // DETACHED_PROCESS
	grupoPropio     = 0x00000200 // CREATE_NEW_PROCESS_GROUP: no recibe nuestro Ctrl+C
	fueraDelTrabajo = 0x01000000 // CREATE_BREAKAWAY_FROM_JOB
)

// lanzarDesligado arranca el programa de modo que siga vivo cuando este proceso
// termine. Claude Code puede agrupar sus procesos en un «job object» que los
// mata juntos; se intenta salir de él y, si no lo permite, se lanza sin eso.
func lanzarDesligado(preparar func() *exec.Cmd) error {
	var err error
	for _, banderas := range []uint32{sinConsola | grupoPropio | fueraDelTrabajo, sinConsola | grupoPropio} {
		cmd := preparar() // un exec.Cmd no se puede arrancar dos veces
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: banderas}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release() // no vamos a esperarlo
		}
	}
	return err
}
