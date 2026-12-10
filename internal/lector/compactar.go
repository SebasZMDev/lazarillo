package lector

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// porcentaje reconoce «57% OFF»: pegado al precio se lee «S/67257%».
var porcentaje = regexp.MustCompile(`^\s*\d{1,3}\s*%`)

// compactar prepara la página entera para «navegar»: sin imágenes (si un enlace
// solo tiene una, queda su texto alternativo), sin filtros laterales ni la
// cabecera del sitio, y con los descuentos separados del precio.
func compactar(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		siguiente := c.NextSibling
		switch {
		case c.Type != html.ElementNode:
		case c.Data == "aside", c.Data == "header" && buscar(c, "h1") == nil:
			n.RemoveChild(c)
		case c.Data == "img":
			if alt := atributo(c, "alt"); alt != "" && n.Data == "a" && strings.TrimSpace(textoPlano(n)) == "" {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: alt}, c)
			}
			n.RemoveChild(c)
		default:
			if c.PrevSibling != nil && porcentaje.MatchString(textoPlano(c)) {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, c)
			}
			compactar(c)
		}
		c = siguiente
	}
}

func atributo(n *html.Node, nombre string) string {
	for _, a := range n.Attr {
		if a.Key == nombre {
			return a.Val
		}
	}
	return ""
}
