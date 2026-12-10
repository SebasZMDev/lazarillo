package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"lector-web/internal/puente"
)

// carpetaConfig es donde vive la clave (en Windows, %AppData%\lector-web).
func carpetaConfig() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "lector-web"), nil
}

func leerClave() (string, error) {
	dir, err := carpetaConfig()
	if err != nil {
		return "", err
	}
	return puente.LeerOCrearClave(dir)
}

// nuevoClientePuente prepara el cliente que usa el proceso MCP.
func nuevoClientePuente() (*puente.Cliente, error) {
	clave, err := leerClave()
	if err != nil {
		return nil, err
	}
	return &puente.Cliente{Base: "http://" + puente.Direccion, Clave: clave, Arrancar: arrancarPuente}, nil
}

// navegadorPerezoso crea el cliente recién cuando se usa «navegar»: así un
// problema con la clave no impide que «leer» funcione.
type navegadorPerezoso struct{}

func (navegadorPerezoso) Enviar(ctx context.Context, p puente.Pedido) (puente.Respuesta, error) {
	c, err := nuevoClientePuente()
	if err != nil {
		return puente.Respuesta{}, err
	}
	return c.Enviar(ctx, p)
}

// arrancarPuente lanza «lector-web puente» con este mismo ejecutable.
func arrancarPuente() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return lanzarPuente(exe)
}

func lanzarPuente(exe string) error {
	dir, err := carpetaConfig()
	if err != nil {
		return err
	}
	return lanzarDesligado(func() *exec.Cmd {
		// Stdin, Stdout y Stderr quedan en nil, que significa «dispositivo
		// nulo»: el puente no hereda el canal MCP de este proceso.
		cmd := exec.Command(exe, "puente")
		cmd.Dir = dir // para no dejar ocupada la carpeta del proyecto
		return cmd
	})
}
