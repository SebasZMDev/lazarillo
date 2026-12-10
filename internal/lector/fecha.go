package lector

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var (
	soloFecha  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	enJSONLD   = regexp.MustCompile(`"(dateModified|datePublished)"\s*:\s*"(\d{4}-\d{2}-\d{2})`)
	metaFechas = map[string]int{ // cuanto más alto, más se prefiere
		"article:modified_time": 3, "og:updated_time": 3,
		"article:published_time": 2, "date": 1, "pubdate": 1,
	}
)

// fechaDe saca la fecha que la página declara (la de cambio, si la hay). Solo
// devuelve AAAA-MM-DD: el resto del valor es texto de la página y no entra.
func fechaDe(fuente string) string {
	raiz, err := html.Parse(strings.NewReader(fuente))
	if err != nil {
		return ""
	}
	mejor, peso := "", 0
	proponer := func(valor string, p int) {
		if f := soloFecha.FindString(strings.TrimSpace(valor)); f != "" && p > peso {
			mejor, peso = f, p
		}
	}
	for n := range raiz.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "meta":
			nombre := strings.ToLower(atributo(n, "property"))
			if nombre == "" {
				nombre = strings.ToLower(atributo(n, "name"))
			}
			proponer(atributo(n, "content"), metaFechas[nombre])
		case "script":
			if atributo(n, "type") != "application/ld+json" || n.FirstChild == nil {
				continue
			}
			for _, m := range enJSONLD.FindAllStringSubmatch(n.FirstChild.Data, -1) {
				p := 2
				if m[1] == "dateModified" {
					p = 3
				}
				proponer(m[2], p)
			}
		case "time":
			proponer(atributo(n, "datetime"), 1)
		}
	}
	return mejor
}
