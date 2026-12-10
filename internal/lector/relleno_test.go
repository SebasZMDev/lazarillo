package lector

import (
	"net/url"
	"strings"
	"testing"
)

func TestExtraer_QuitaMenusDelRespaldo(t *testing.T) {
	fuente := `<html><body>
<nav><a href="/a">Más vendidos</a></nav>
<section class="desplegablecambiodepais"><ul><li>Argentina</li></ul></section>
<section style="display: none;"><p>Cerrar Sesión</p></section>
<div class="productos pais160"><p>The Idiot S/ 91,00</p></div>
<footer><p>Pie del sitio</p></footer>
</body></html>`
	art, err := Extraer(fuente, &url.URL{Scheme: "https", Host: "tienda.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(art.Markdown, "The Idiot S/ 91,00") {
		t.Errorf("se perdió el producto:\n%s", art.Markdown)
	}
	for _, s := range []string{"Más vendidos", "Argentina", "Cerrar Sesión", "Pie del sitio"} {
		if strings.Contains(art.Markdown, s) {
			t.Errorf("quedó %q:\n%s", s, art.Markdown)
		}
	}
}
