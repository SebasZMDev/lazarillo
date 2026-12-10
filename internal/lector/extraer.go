// Package lector convierte páginas web en Markdown limpio para un modelo de IA.
//
// En Go, cada carpeta es un paquete. Lo que empieza con mayúscula (Extraer,
// Articulo) es exportado: visible desde otros paquetes. Lo que empieza con
// minúscula (textoPlano) es privado del paquete.
package lector

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	readability "codeberg.org/readeck/go-readability"
	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
)

// Articulo es el contenido principal de una página ya convertido a Markdown.
type Articulo struct {
	Titulo     string
	Markdown   string
	LargoTexto int // runas del texto plano, sin espacios repetidos ni al borde
}

// Extraer busca el contenido principal del HTML (como el «modo lectura» de
// Firefox) y lo devuelve en Markdown con enlaces absolutos respecto de pagina.
// Si no encuentra un artículo, o el que encuentra es corto y el <body> tiene
// más texto (foros y listados armados con tablas), convierte el <body> completo.
func Extraer(htmlFuente string, pagina *url.URL) (Articulo, error) {
	dominio := pagina.Scheme + "://" + pagina.Host
	htmlFuente = sinRelleno(htmlFuente)

	// Go no tiene excepciones: las funciones devuelven (valor, error) y quien
	// llama decide qué hacer. Aquí un error de readability no es fatal.
	var lectura *Articulo
	art, err := readability.FromReader(strings.NewReader(htmlFuente), pagina)
	if err == nil && strings.TrimSpace(art.TextContent) != "" {
		md, err := htmltomarkdown.ConvertString(art.Content, converter.WithDomain(dominio))
		if err != nil {
			return Articulo{}, fmt.Errorf("convertir artículo a Markdown: %w", err)
		}
		lectura = &Articulo{
			Titulo:     limpiarTitulo(art.Title, htmlFuente),
			Markdown:   strings.TrimSpace(acortarEnlaces(md)),
			LargoTexto: largo(art.TextContent),
		}
		if lectura.LargoTexto >= UmbralVacia {
			return *lectura, nil
		}
	}

	body, err := extraerBody(htmlFuente, dominio)
	if err != nil || (lectura != nil && lectura.LargoTexto >= body.LargoTexto) {
		if lectura != nil {
			return *lectura, nil
		}
		return Articulo{}, err
	}
	return body, nil
}

// ExtraerTodo convierte la página entera, sin menús ni bloques ocultos. Es para
// «navegar», donde un listado de productos no debe confundirse con un artículo.
func ExtraerTodo(htmlFuente string, pagina *url.URL) (Articulo, error) {
	doc, err := html.Parse(strings.NewReader(sinRelleno(htmlFuente)))
	if err != nil {
		return Articulo{}, fmt.Errorf("leer HTML: %w", err)
	}
	compactar(doc)
	var sb strings.Builder
	if err := html.Render(&sb, doc); err != nil {
		return Articulo{}, fmt.Errorf("procesar la página: %w", err)
	}
	return extraerBody(sb.String(), pagina.Scheme+"://"+pagina.Host)
}

// extraerBody es el respaldo: convierte todo el <body> y calcula su texto.
func extraerBody(htmlFuente, dominio string) (Articulo, error) {
	doc, err := html.Parse(strings.NewReader(htmlFuente))
	if err != nil {
		return Articulo{}, fmt.Errorf("leer HTML: %w", err)
	}

	body := buscar(doc, "body")
	if body == nil {
		body = doc
	}

	var buf bytes.Buffer
	if err := html.Render(&buf, body); err != nil {
		return Articulo{}, fmt.Errorf("procesar <body>: %w", err)
	}
	md, err := htmltomarkdown.ConvertString(buf.String(), converter.WithDomain(dominio))
	if err != nil {
		return Articulo{}, fmt.Errorf("convertir <body> a Markdown: %w", err)
	}

	var titulo string
	if t := buscar(doc, "title"); t != nil {
		titulo = textoPlano(t)
	}

	return Articulo{
		Titulo:     strings.TrimSpace(titulo),
		Markdown:   strings.TrimSpace(acortarEnlaces(md)),
		LargoTexto: largo(textoPlano(body)),
	}, nil
}

// limpiarTitulo quita el nombre del sitio del <title> ("Guía | Blog de Go")
// cuando el primer <h1> de la página coincide con su comienzo.
func limpiarTitulo(titulo, htmlFuente string) string {
	titulo = strings.Join(strings.Fields(titulo), " ")
	doc, err := html.Parse(strings.NewReader(htmlFuente))
	if err != nil {
		return titulo
	}
	if h1 := buscar(doc, "h1"); h1 != nil {
		texto := strings.Join(strings.Fields(textoPlano(h1)), " ")
		if texto != "" && strings.HasPrefix(titulo, texto) {
			return texto
		}
	}
	return titulo
}

// buscar recorre el árbol HTML en profundidad y devuelve el primer elemento
// con esa etiqueta, o nil si no existe.
func buscar(n *html.Node, etiqueta string) *html.Node {
	if n.Type == html.ElementNode && n.Data == etiqueta {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := buscar(c, etiqueta); r != nil {
			return r
		}
	}
	return nil
}

// textoPlano junta el texto visible de un nodo, sin scripts ni estilos.
func textoPlano(n *html.Node) string {
	var sb strings.Builder
	// Una función puede guardarse en una variable; declararla antes permite
	// que se llame a sí misma (recursión).
	var recorrer func(*html.Node)
	recorrer = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template":
				return
			}
		}
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
			sb.WriteString(" ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			recorrer(c)
		}
	}
	recorrer(n)
	return sb.String()
}

// largo cuenta runas (caracteres Unicode, no bytes) del texto normalizado:
// "ñ" ocupa 2 bytes en UTF-8 pero es 1 runa.
func largo(s string) int {
	return len([]rune(strings.Join(strings.Fields(s), " ")))
}
