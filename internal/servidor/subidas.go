package servidor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// carpetaSubidas es el único sitio del que «subir» puede tomar archivos: una
// página no debe poder convencer a la IA de mandar cualquier cosa de la PC.
func carpetaSubidas() (string, error) {
	if c := os.Getenv("LECTOR_WEB_SUBIDAS"); c != "" {
		return c, nil
	}
	casa, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(casa, "lector-web-subidas"), nil
}

// rutaDeSubida devuelve la ruta real del archivo, o un error si no está dentro
// de la carpeta permitida.
func rutaDeSubida(pedida string) (string, error) {
	carpeta, err := carpetaSubidas()
	if err != nil {
		return "", err
	}
	fuera := fmt.Errorf("solo se suben archivos de %s: copia ahí el archivo y da su nombre", carpeta)
	if pedida == "" {
		return "", errors.New("falta valor (nombre del archivo)")
	}
	// Primero solo el texto, sin tocar el disco: consultar una ruta de red ya
	// manda las credenciales de Windows a ese servidor.
	if strings.HasPrefix(filepath.ToSlash(pedida), "//") {
		return "", fuera
	}
	ruta := filepath.Clean(pedida)
	if !filepath.IsAbs(ruta) {
		ruta = filepath.Join(carpeta, ruta)
	}
	if r, err := filepath.Rel(carpeta, ruta); err != nil || !filepath.IsLocal(r) {
		return "", fuera
	}
	// Se resuelven los enlaces antes de comparar: uno dentro podría apuntar fuera.
	base, err := filepath.EvalSymlinks(carpeta)
	if err != nil {
		return "", fuera
	}
	real, err := filepath.EvalSymlinks(ruta)
	if err != nil {
		return "", fuera
	}
	relativa, err := filepath.Rel(base, real)
	if err != nil || !filepath.IsLocal(relativa) {
		return "", fuera
	}
	if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
		return "", fuera
	}
	return real, nil
}
