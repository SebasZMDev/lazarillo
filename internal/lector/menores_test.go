package lector

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
)

func TestLeerAvisaCuandoElRenderFalla(t *testing.T) {
	l := &Lector{
		descargar: func(context.Context, string) (Descarga, error) {
			return Descarga{ContentType: "text/html", Cuerpo: "<html><body><p>poco texto</p></body></html>"}, nil
		},
		renderizar: func(context.Context, string) (Descarga, error) {
			return Descarga{}, errors.New("Chrome explotó")
		},
	}
	r, err := l.Leer(context.Background(), "https://ejemplo.com", Opciones{})
	if err != nil {
		t.Fatal(err)
	}
	if s := Formatear(r); !strings.Contains(s, "Aviso: ") || !strings.Contains(s, "Chrome explotó") {
		t.Errorf("falta el motivo del fallo en la salida:\n%s", s)
	}
}

func TestLeerAvisaCuandoSeCortaLaDescarga(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(strings.Repeat("a", maxBytesDescarga+1)))
	}))
	defer srv.Close()

	r, err := Nuevo(NuevoClienteHTTP(), nil).Leer(context.Background(), srv.URL, Opciones{})
	if err != nil {
		t.Fatal(err)
	}
	if s := Formatear(r); !strings.Contains(s, "5 MB") {
		t.Errorf("no avisa del corte de 5 MB:\n%.300s", s)
	}
}

func TestErroresDeRedEnCastellano(t *testing.T) {
	lento := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer lento.Close()

	esc, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cerrado := "http://" + esc.Addr().String()
	esc.Close()

	casos := []struct{ nombre, url, quiero string }{
		{"tiempo agotado", lento.URL, "tardó demasiado"},
		{"conexión rechazada", cerrado, "no se pudo conectar"},
		{"dominio inexistente", "http://no-existe.invalid", "no encontré el dominio"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			cliente := &http.Client{Timeout: 50 * time.Millisecond}
			if c.nombre != "tiempo agotado" {
				cliente.Timeout = 10 * time.Second
			}
			_, err := Descargar(context.Background(), cliente, c.url)
			if err == nil || !strings.Contains(err.Error(), c.quiero) {
				t.Errorf("error = %v, quiero que diga %q", err, c.quiero)
			}
		})
	}
}

func TestArranqueDeChromeTieneLimite(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("sin Chrome instalado")
	}
	soltar := make(chan struct{})
	defer close(soltar)

	r := NuevoRenderizador()
	r.timeoutArranque = 50 * time.Millisecond
	r.lanzar = func(*launcher.Launcher) (string, error) {
		<-soltar
		return "", errors.New("tarde")
	}

	fin := make(chan error, 1)
	go func() {
		_, err := r.conectar()
		fin <- err
	}()
	select {
	case err := <-fin:
		if err == nil || !strings.Contains(err.Error(), "no arrancó a tiempo") {
			t.Errorf("error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("conectar se quedó colgado")
	}
}

func TestChromeNoEncontradoNoHablaDeRuta(t *testing.T) {
	if strings.Contains(ErrChromeNoEncontrado.Error(), "ruta") {
		t.Errorf("no hay ruta configurable: %q", ErrChromeNoEncontrado)
	}
}

func TestElCorteNoRompeLasTildes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Sin charset, y con una «ñ» (2 bytes) justo encima del límite.
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("a" + strings.Repeat("ñ", maxBytesDescarga/2+1)))
	}))
	defer srv.Close()

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(d.Cuerpo, "añññ") || !strings.HasSuffix(d.Cuerpo, "ñ") {
		t.Errorf("texto estropeado: empieza %q", d.Cuerpo[:12])
	}
}
