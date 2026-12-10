package lector

import (
	"net/url"
	"strings"
	"testing"
)

func TestExtraer_QuitaURLsEnormes(t *testing.T) {
	larga := "https://anuncios.invalid/clic?x=" + strings.Repeat("a", 400)
	fuente := `<html><body><p>Texto de relleno.</p>` +
		`<a href="` + larga + `">Visitar sitio</a> ` +
		`<a href="` + larga + `" title="Anuncio">Con título</a> ` +
		`<a href="` + larga + `"><img src="/mini.png" alt="miniatura"></a> ` +
		`<img src="` + larga + `" alt="pixel"> ` +
		`<a href="/watch?v=abc">Video corto</a></body></html>`
	art, err := Extraer(fuente, &url.URL{Scheme: "https", Host: "ejemplo.com"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(art.Markdown, "anuncios.invalid") {
		t.Errorf("quedó una URL enorme:\n%s", art.Markdown)
	}
	for _, s := range []string{"Visitar sitio", "Con título", "mini.png", "(https://ejemplo.com/watch?v=abc)"} {
		if !strings.Contains(art.Markdown, s) {
			t.Errorf("falta %q en:\n%s", s, art.Markdown)
		}
	}
}
