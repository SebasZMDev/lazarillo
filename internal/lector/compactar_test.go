package lector

import (
	"net/url"
	"strings"
	"testing"
)

func TestExtraerTodo_Compacto(t *testing.T) {
	fuente := `<html><body>
<header><ul><li><a href="/c">Categorías</a></li></ul></header>
<aside><h3>Marca</h3></aside>
<article><header><h1>Resultados</h1></header>
<a href="/p"><img src="/foto.webp" alt="Audífono repetido"><h3>Audífono</h3></a>
<a href="/carro"><img src="/c.png" alt="Ver carrito"></a>
<p><span>S/672</span><span>57% OFF</span></p>
<p><span>S/</span><span>84</span><span>,82</span></p></article>
</body></html>`
	art, err := ExtraerTodo(fuente, &url.URL{Scheme: "https", Host: "tienda.test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Resultados", "Audífono", "Ver carrito", "S/672 57% OFF", "S/84,82"} {
		if !strings.Contains(art.Markdown, s) {
			t.Errorf("falta %q en:\n%s", s, art.Markdown)
		}
	}
	for _, s := range []string{"foto.webp", "repetido", "Categorías", "Marca"} {
		if strings.Contains(art.Markdown, s) {
			t.Errorf("sobra %q en:\n%s", s, art.Markdown)
		}
	}
}
