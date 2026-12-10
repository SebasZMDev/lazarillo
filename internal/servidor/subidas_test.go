package servidor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSubirSoloDesdeLaCarpetaPermitida(t *testing.T) {
	base := t.TempDir()
	carpeta := filepath.Join(base, "subidas")
	if err := os.MkdirAll(filepath.Join(carpeta, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{filepath.Join(carpeta, "cv.pdf"), filepath.Join(base, "secreto.txt")} {
		if err := os.WriteFile(r, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LECTOR_WEB_SUBIDAS", carpeta)
	f := &falso{}
	cs := conectarCon(t, f)

	for _, malo := range []string{"../secreto.txt", filepath.Join(base, "secreto.txt"), "sub", "no-existe.pdf", ""} {
		texto, esError := navegar(t, cs, paso{"accion": "subir", "ref": "e1", "valor": malo})
		if !esError {
			t.Errorf("%q debía rechazarse: %q", malo, texto)
		}
	}
	if len(f.pedidos) != 0 {
		t.Fatalf("se enviaron pedidos: %+v", f.pedidos)
	}

	navegar(t, cs, paso{"accion": "subir", "ref": "e1", "valor": "cv.pdf"})
	if len(f.pedidos) != 1 {
		t.Fatalf("no se envió")
	}
	ruta := f.pedidos[0].Pasos[0].Valor
	if !filepath.IsAbs(ruta) || !strings.HasSuffix(ruta, "cv.pdf") {
		t.Errorf("ruta = %q", ruta)
	}
}

// Una ruta de red no debe ni consultarse: en Windows eso ya manda credenciales.
func TestSubirRechazaRutasDeRedSinTocarlas(t *testing.T) {
	t.Setenv("LECTOR_WEB_SUBIDAS", t.TempDir())
	for _, r := range []string{`\\192.0.2.1\x\a.txt`, `//192.0.2.1/x/a.txt`, `\\?\UNC\192.0.2.1\x\a`} {
		antes := time.Now()
		if _, err := rutaDeSubida(r); err == nil {
			t.Errorf("%q aceptada", r)
		}
		if d := time.Since(antes); d > time.Second {
			t.Errorf("%q tardó %v: salió a la red", r, d)
		}
	}
}
