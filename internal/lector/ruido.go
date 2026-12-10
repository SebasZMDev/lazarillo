package lector

import (
	"regexp"
	"strings"
)

// destino es el «(url "título")» de un enlace Markdown. La URL no lleva
// espacios y puede tener un nivel de paréntesis. Se exige que parezca una URL,
// para no tocar código como a[i](x y z).
const destino = `\((?:https?:|/|#|\.|mailto:)(?:[^()\s]|\([^()\s]*\))*(?:\s+"(?:[^"\\]|\\.)*")?\)`

var (
	imagenes = regexp.MustCompile(`!\[[^\]]*\]` + destino)
	llamadas = regexp.MustCompile(`\[\\\[[^\]]{1,12}\\\]\]` + destino) // [\[3\]]: nota al pie
	enlaces  = regexp.MustCompile(`\[((?:\\.|[^\[\]\\]|\[[^\[\]]*\])*)\]` + destino)
)

// sinRuido deja el texto y quita lo que solo gasta espacio en un pasaje:
// imágenes, direcciones de los enlaces y notas al pie. Con «leer» se ve todo.
func sinRuido(md string) string {
	lineas := strings.Split(md, "\n")
	salida := lineas[:0]
	for _, l := range lineas {
		// Las líneas de la lista de referencias enlazan de vuelta al texto.
		if strings.Contains(l, "#cite_ref") {
			continue
		}
		l = imagenes.ReplaceAllString(l, "")
		l = llamadas.ReplaceAllString(l, "")
		l = enlaces.ReplaceAllString(l, "$1")
		salida = append(salida, l)
	}
	return strings.Join(salida, "\n")
}
