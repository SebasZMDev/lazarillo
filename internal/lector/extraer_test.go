package lector

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// urlDePrueba es un ayudante: en Go las pruebas suelen tener funciones
// auxiliares que reciben *testing.T y llaman t.Helper() para que los
// errores apunten a la línea de la prueba y no a la del ayudante.
func urlDePrueba(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("URL de prueba inválida %q: %v", s, err)
	}
	return u
}

func TestExtraer_QuitaMenuYDejaArticulo(t *testing.T) {
	html, err := os.ReadFile("../../testdata/articulo.html")
	if err != nil {
		t.Fatal(err)
	}

	art, err := Extraer(string(html), urlDePrueba(t, "https://ejemplo.com/blog/post"))
	if err != nil {
		t.Fatalf("Extraer devolvió error: %v", err)
	}

	if art.Titulo != "Guía de goroutines" {
		t.Errorf("Titulo = %q, quería %q", art.Titulo, "Guía de goroutines")
	}
	if !strings.Contains(art.Markdown, "compartir memoria") {
		t.Errorf("falta el texto del artículo en:\n%s", art.Markdown)
	}
	for _, basura := range []string{"Tienda", "Empleos", "Ingresar", "© 2026 Sitio"} {
		if strings.Contains(art.Markdown, basura) {
			t.Errorf("el Markdown no debería contener %q:\n%s", basura, art.Markdown)
		}
	}
	if !strings.Contains(art.Markdown, "(https://ejemplo.com/docs/canales)") {
		t.Errorf("el enlace relativo no se volvió absoluto:\n%s", art.Markdown)
	}
	if art.LargoTexto <= 200 {
		t.Errorf("LargoTexto = %d, quería > 200", art.LargoTexto)
	}
}

func TestExtraer_SinArticulo_UsaBody(t *testing.T) {
	art, err := Extraer("<html><body><p>Hola mundo</p></body></html>", urlDePrueba(t, "https://ejemplo.com/"))
	if err != nil {
		t.Fatalf("Extraer devolvió error: %v", err)
	}
	if !strings.Contains(art.Markdown, "Hola mundo") {
		t.Errorf("Markdown = %q, quería que contenga %q", art.Markdown, "Hola mundo")
	}
	if want := len([]rune("Hola mundo")); art.LargoTexto != want {
		t.Errorf("LargoTexto = %d, quería %d", art.LargoTexto, want)
	}
}

func TestExtraer_ForoEnTablas_UsaBody(t *testing.T) {
	// Copia real de Hacker News: readability se queda con un solo comentario.
	html, err := os.ReadFile("../../testdata/hn-item.html")
	if err != nil {
		t.Fatal(err)
	}

	art, err := Extraer(string(html), urlDePrueba(t, "https://news.ycombinator.com/item?id=1"))
	if err != nil {
		t.Fatalf("Extraer: %v", err)
	}
	for _, s := range []string{"rising star of venture capital", "Sandhill Road"} {
		if !strings.Contains(art.Markdown, s) {
			t.Errorf("falta %q en:\n%s", s, art.Markdown)
		}
	}
	if art.LargoTexto < 200 {
		t.Errorf("LargoTexto = %d, quería >= 200", art.LargoTexto)
	}
}

func TestExtraer_PaginaVacia(t *testing.T) {
	html := `<html><body><div id="root"></div><script src="app.js"></script></body></html>`
	art, err := Extraer(html, urlDePrueba(t, "https://ejemplo.com/"))
	if err != nil {
		t.Fatalf("Extraer devolvió error: %v", err)
	}
	if art.LargoTexto >= 200 {
		t.Errorf("LargoTexto = %d, quería < 200", art.LargoTexto)
	}
}
