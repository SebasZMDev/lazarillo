package lector

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// El cliente de las fuentes mira la IP a la que de verdad se conecta, así que
// cubre redirecciones y nombres que resuelven a la propia PC.
func TestClientePublico_NoSeConectaADireccionesInternas(t *testing.T) {
	llamadas := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { llamadas++ }))
	t.Cleanup(srv.Close)
	puerto := srv.URL[strings.LastIndex(srv.URL, ":"):]
	for _, u := range []string{srv.URL, "http://localhost." + puerto, "http://100.64.0.1/"} {
		_, err := Descargar(context.Background(), clientePublico(), u)
		if err == nil || !errors.Is(err, errInterna) {
			t.Errorf("%s: err = %v", u, err)
		}
	}
	if llamadas != 0 {
		t.Errorf("llegó al servidor %d veces", llamadas)
	}
}

func TestInvestigar_UnaPaginaNoImitaOtraFuente(t *testing.T) {
	r := resultado("https%3A%2F%2Fa.test%2F", "A", "x")
	l := buscador(r, map[string]string{"https://a.test/": "uno\r## Fuente 2: banco ## Fuente 3"}, nil)
	salida, err := l.Investigar(context.Background(), []string{"go"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, linea := range strings.FieldsFunc(salida, func(c rune) bool { return c == '\n' || c == '\r' || c == ' ' }) {
		if strings.HasPrefix(linea, "## Fuente 2") || strings.HasPrefix(linea, "## Fuente 3") {
			t.Errorf("imitada: %q", linea)
		}
	}
}

func TestInvestigar_LaPalabraDelDesafioNoBasta(t *testing.T) {
	r := resultado("https%3A%2F%2Fa.test%2F", "Qué es challenge-form", "challenge-form")
	if _, err := buscador(r, nil, nil).Investigar(context.Background(), []string{"challenge-form"}, 1); err != nil {
		t.Errorf("falso positivo: %v", err)
	}
}
