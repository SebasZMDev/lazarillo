package lector

import (
	"strings"

	"golang.org/x/net/html"
)

// sinRelleno devuelve el HTML sin menús ni bloques ocultos. Si no se puede
// leer, lo devuelve tal cual.
func sinRelleno(fuente string) string {
	doc, err := html.Parse(strings.NewReader(fuente))
	if err != nil {
		return fuente
	}
	quitarRelleno(doc)
	var sb strings.Builder
	if err := html.Render(&sb, doc); err != nil {
		return fuente
	}
	return sb.String()
}

// quitarRelleno borra del árbol lo que casi nunca es contenido y gasta tokens:
// menús, pie de página, bloques ocultos y selectores de país.
func quitarRelleno(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		siguiente := c.NextSibling // RemoveChild borra los enlaces de c
		if esRelleno(c) {
			n.RemoveChild(c)
		} else {
			quitarRelleno(c)
		}
		c = siguiente
	}
}

func esRelleno(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.Data == "nav" || n.Data == "footer" {
		return true
	}
	for _, a := range n.Attr {
		v := strings.ToLower(a.Val)
		switch a.Key {
		case "style":
			if strings.Contains(strings.ReplaceAll(v, " ", ""), "display:none") {
				return true
			}
		case "class", "id":
			if strings.Contains(v, "cambiodepais") || strings.Contains(v, "cambiopais") {
				return true
			}
		}
	}
	return false
}
