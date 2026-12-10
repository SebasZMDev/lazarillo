package servidor

import (
	"strings"
	"testing"
)

func TestLaDescripcionMencionaForzarRender(t *testing.T) {
	if !strings.Contains(descripcionLeer, "forzar_render") {
		t.Errorf("descripción sin forzar_render: %q", descripcionLeer)
	}
}
