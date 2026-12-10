package lector

import "regexp"

// Las URL de seguimiento (anuncios, sobre todo) miden miles de caracteres y
// gastan tokens sin servir de nada: a partir de este largo se quitan. En
// «navegar» se hace clic por texto o ref, así que no se pierde la acción.
// El límite de repetición de las regexp de Go es 1000.
const urlEnorme = `\(<?[^()\s]{300}[^()\s]*(?: "[^"\n]*")?\)`

var (
	imagenEnorme = regexp.MustCompile(`!\[[^\[\]]*\]` + urlEnorme)
	// El texto del enlace puede llevar dentro otro par de corchetes (una imagen).
	enlaceEnorme = regexp.MustCompile(`\[((?:[^\[\]]|\[[^\[\]]*\](?:\([^()]*\))?)*)\]` + urlEnorme)
)

// acortarEnlaces quita las imágenes con URL enorme y deja solo el texto de los
// enlaces con URL enorme.
func acortarEnlaces(md string) string {
	md = imagenEnorme.ReplaceAllString(md, "")
	return enlaceEnorme.ReplaceAllString(md, "$1")
}
