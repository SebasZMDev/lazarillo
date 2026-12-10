package lector

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// sinTildes deja cada letra en una sola runa, así las posiciones del texto
// original y del normalizado coinciden.
var sinTildes = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u")

func normalizar(s string) string { return sinTildes.Replace(strings.Map(unicode.ToLower, s)) }

// Palabras que no ayudan a saber de qué trata un párrafo.
var vacias = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "how": true, "what": true, "are": true, "can": true,
	"que": true, "como": true, "para": true, "con": true, "por": true, "los": true, "las": true, "una": true,
	"del": true, "cual": true,
}

// terminos saca las palabras útiles de las consultas, sin repetir. Las de dos
// letras se quedan solo si no son artículos: «go» o «js» importan.
func terminos(consultas []string) []string {
	var salida []string
	for _, c := range consultas {
		for _, p := range strings.FieldsFunc(normalizar(c), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			corta := len([]rune(p)) < 3 && p != "go" && p != "js" && p != "ia"
			if !corta && !vacias[p] && !slices.Contains(salida, p) {
				salida = append(salida, p)
			}
		}
	}
	return salida
}

// pasajes devuelve, dentro de max runas, los párrafos que más palabras de la
// consulta tienen, en el orden en que aparecen. Sin coincidencias, el comienzo.
func pasajes(texto string, buscadas []string, max int) string {
	type bloque struct {
		pos, puntos, veces int
		texto              []rune
	}
	var con []bloque
	for pos, p := range strings.Split(texto, "\n\n") {
		p = strings.TrimSpace(p)
		plano := normalizar(p)
		b := bloque{pos: pos, texto: []rune(p)}
		primera := -1
		for _, t := range buscadas {
			if n := strings.Count(plano, t); n > 0 {
				b.puntos++
				b.veces += n
				if i := len([]rune(plano[:strings.Index(plano, t)])); primera < 0 || i < primera {
					primera = i
				}
			}
		}
		if b.puntos == 0 {
			continue
		}
		// Un párrafo enorme se recorta alrededor de la primera coincidencia.
		if tope := max * 2 / 3; len(b.texto) > tope {
			desde := min(len(b.texto)-tope, maximo(0, primera-tope/3))
			b.texto = b.texto[desde : desde+tope]
		}
		con = append(con, b)
	}
	if len(con) == 0 {
		r := []rune(texto)
		return string(r[:min(len(r), max)])
	}
	// Primero los de más palabras distintas; a igualdad, más apariciones.
	slices.SortStableFunc(con, func(a, b bloque) int { return cmp.Or(b.puntos-a.puntos, b.veces-a.veces) })

	const separador = "\n\n[…]\n\n"
	var elegidos []bloque
	usado := 0
	for _, b := range con {
		costo := len(b.texto) + len([]rune(separador))
		if usado+len(b.texto) > max {
			continue
		}
		usado += costo
		elegidos = append(elegidos, b)
	}
	slices.SortFunc(elegidos, func(a, b bloque) int { return a.pos - b.pos })
	partes := make([]string, len(elegidos))
	for i, b := range elegidos {
		partes[i] = string(b.texto)
	}
	return strings.Join(partes, separador)
}

// maximo existe porque el parámetro «max» de pasajes tapa la función del lenguaje.
func maximo(a, b int) int {
	if a > b {
		return a
	}
	return b
}
