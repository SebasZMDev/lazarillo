package lector

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// resultado imita un bloque de la página de resultados de DuckDuckGo.
func resultado(destino, titulo, resumen string) string {
	href := "//duckduckgo.com/l/?uddg=" + destino + "&amp;rut=abc"
	return `<div class="result"><h2><a class="result__a" href="` + href + `">` + titulo + `</a></h2>` +
		`<a class="result__snippet" href="` + href + `">` + resumen + `</a></div>`
}

func buscador(resultados string, paginas map[string]string, pedidas *[]string) *Lector {
	return &Lector{
		descargar: func(_ context.Context, u string) (Descarga, error) {
			if strings.HasPrefix(u, "https://html.duckduckgo.com/") {
				return Descarga{URLFinal: u, ContentType: "text/html", Cuerpo: "<html><body>" + resultados + "</body></html>"}, nil
			}
			if pedidas != nil {
				*pedidas = append(*pedidas, u)
			}
			cuerpo, hay := paginas[u]
			if !hay {
				return Descarga{}, errors.New("caída")
			}
			return Descarga{URLFinal: u, ContentType: "text/plain", Cuerpo: cuerpo}, nil
		},
		renderizar: func(context.Context, string) (Descarga, error) { return Descarga{}, errors.New("sin Chrome") },
	}
}

func TestInvestigar_LeeLasFuentesEnOrden(t *testing.T) {
	r := resultado("https%3A%2F%2Fa.test%2Fx", "Primera", "resumen A") +
		resultado("https%3A%2F%2Fa.test%2Fx", "Repetida", "otra vez") +
		resultado("http%3A%2F%2F127.0.0.1%2Fadmin", "Local", "no") +
		resultado("http%3A%2F%2Flocalhost%3A8000%2F", "Local 2", "no") +
		resultado("https%3A%2F%2Fb.test%2Fcaida", "Caída", "resumen B") +
		resultado("https%3A%2F%2Fc.test%2F", "Tercera", "resumen C") +
		resultado("https%3A%2F%2Fd.test%2F", "Cuarta", "sobra")
	l := buscador(r, map[string]string{"https://a.test/x": "texto de A", "https://c.test/": strings.Repeat("c", 9000)}, nil)

	salida, err := l.Investigar(context.Background(), []string{"go"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	orden := []string{"Contenido externo", "Primera", "texto de A", "Caída", "no se pudo leer", "resumen B", "Tercera"}
	resto := salida
	for _, s := range orden {
		i := strings.Index(resto, s)
		if i < 0 {
			t.Fatalf("falta %q en orden:\n%.600s", s, salida)
		}
		resto = resto[i:]
	}
	for _, no := range []string{"Local", "Cuarta", "Repetida", strings.Repeat("c", maxPorFuente+1)} {
		if strings.Contains(salida, no) {
			t.Errorf("no debía salir %.20q", no)
		}
	}
}

func TestInvestigar_DesafioAntiBotsEsError(t *testing.T) {
	l := buscador(`<form id="challenge-form" action="//duckduckgo.com/anomaly.js"></form>`, nil, nil)
	if _, err := l.Investigar(context.Background(), []string{"go"}, 3); err == nil || !strings.Contains(err.Error(), "bot") {
		t.Errorf("err = %v", err)
	}
}

func TestInvestigar_SinResultadosNiConsulta(t *testing.T) {
	l := buscador("", nil, nil)
	for _, c := range []string{"", "   ", "nada"} {
		if _, err := l.Investigar(context.Background(), []string{c}, 3); err == nil {
			t.Errorf("%q debía fallar", c)
		}
	}
}

func TestInvestigar_TopeDeFuentes(t *testing.T) {
	var r string
	for _, h := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		r += resultado("https%3A%2F%2F"+h+".test%2F", h, h)
	}

	l := buscador(r, nil, nil)
	salida, err := l.Investigar(context.Background(), []string{"go"}, 50)
	if err != nil {
		t.Fatal(err)
	}

	if n := strings.Count(salida, "no se pudo leer"); n != maxFuentes {
		t.Errorf("fuentes = %d", n)
	}
}
