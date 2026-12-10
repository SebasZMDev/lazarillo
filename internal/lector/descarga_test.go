package lector

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// servidor levanta un servidor HTTP local para la prueba y lo apaga al final.
// t.Cleanup registra algo que se ejecuta cuando termina la prueba.
func servidor(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func TestDescargar_HTMLUTF8(t *testing.T) {
	var agente string
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		agente = r.UserAgent()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte("<html><body><h1>Hola</h1></body></html>"))
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if d.ContentType != "text/html" {
		t.Errorf("ContentType = %q, quería %q", d.ContentType, "text/html")
	}
	if !strings.Contains(d.Cuerpo, "<h1>Hola</h1>") {
		t.Errorf("Cuerpo = %q", d.Cuerpo)
	}
	if agente != "Mozilla/5.0 (compatible; lector-web/0.1)" {
		t.Errorf("User-Agent = %q", agente)
	}
}

func TestDescargar_Latin1(t *testing.T) {
	// "Educación en Perú" en ISO-8859-1: ó = 0xF3, ú = 0xFA (un byte cada una).
	latin1 := []byte("<html><body><p>Educaci\xf3n en Per\xfa</p></body></html>")
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		w.Write(latin1)
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if !strings.Contains(d.Cuerpo, "Educación en Perú") {
		t.Errorf("las tildes no se decodificaron: %q", d.Cuerpo)
	}
}

func TestDescargar_SigueRedireccion(t *testing.T) {
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/viejo" {
			http.Redirect(w, r, "/nuevo", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>nuevo</p>"))
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL+"/viejo")
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if !strings.HasSuffix(d.URLFinal, "/nuevo") {
		t.Errorf("URLFinal = %q, quería que termine en /nuevo", d.URLFinal)
	}
}

func TestDescargar_Error404(t *testing.T) {
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	_, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	// errors.As busca dentro de la cadena de errores uno del tipo pedido.
	var errHTTP *ErrorHTTP
	if !errors.As(err, &errHTTP) {
		t.Fatalf("err = %v, quería *ErrorHTTP", err)
	}
	if errHTTP.Codigo != 404 {
		t.Errorf("Codigo = %d, quería 404", errHTTP.Codigo)
	}
}

func TestDescargar_PDFNoSoportado(t *testing.T) {
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write([]byte("%PDF-1.7"))
	})

	_, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if !errors.Is(err, ErrTipoNoSoportado) {
		t.Fatalf("err = %v, quería ErrTipoNoSoportado", err)
	}
}

func TestDescargar_TextoPlanoYJSON(t *testing.T) {
	// Prueba de tabla: el estilo habitual en Go para varios casos parecidos.
	casos := []struct {
		cabecera, esperado, cuerpo string
	}{
		{"text/plain; charset=utf-8", "text/plain", "hola"},
		{"application/json", "application/json", `{"a":1}`},
	}
	for _, c := range casos {
		t.Run(c.esperado, func(t *testing.T) {
			srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", c.cabecera)
				w.Write([]byte(c.cuerpo))
			})
			d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
			if err != nil {
				t.Fatalf("Descargar: %v", err)
			}
			if d.ContentType != c.esperado || d.Cuerpo != c.cuerpo {
				t.Errorf("got (%q, %q), quería (%q, %q)", d.ContentType, d.Cuerpo, c.esperado, c.cuerpo)
			}
		})
	}
}

func TestDescargar_LimiteDeTamano(t *testing.T) {
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(strings.Repeat("a", 6<<20)))
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if len(d.Cuerpo) > 5<<20 {
		t.Errorf("len(Cuerpo) = %d, quería <= %d", len(d.Cuerpo), 5<<20)
	}
}

// Más de 1 KB de ASCII antes del primer acento: así charset no puede
// adivinar por los primeros bytes y antes caía en windows-1252.
var rellenoASCII = strings.Repeat("a", 2048)

func TestDescargar_JSONSinCharsetEsUTF8(t *testing.T) {
	cuerpo := `{"relleno":"` + rellenoASCII + `","pais":"Perú","ave":"ñandú"}`
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(cuerpo))
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if d.Cuerpo != cuerpo {
		t.Errorf("el JSON UTF-8 se decodificó mal: …%s", d.Cuerpo[len(d.Cuerpo)-40:])
	}
}

func TestDescargar_HTMLSinCharsetPeroUTF8(t *testing.T) {
	cuerpo := "<html><body><p>" + rellenoASCII + "</p><p>Educación en Perú</p></body></html>"
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(cuerpo))
	})

	d, err := Descargar(context.Background(), NuevoClienteHTTP(), srv.URL)
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if !strings.Contains(d.Cuerpo, "Educación en Perú") {
		t.Errorf("el HTML UTF-8 sin charset se decodificó mal: …%s", d.Cuerpo[len(d.Cuerpo)-50:])
	}
}

func TestErrorDeRed_MensajeSinIngles(t *testing.T) {
	original := errors.New("x509: certificate signed by unknown authority")
	err := errorDeRed("https://a.test", original)
	if strings.Contains(err.Error(), "certificate") {
		t.Errorf("mensaje con inglés: %q", err)
	}
	if !errors.Is(err, original) {
		t.Error("se perdió el error original")
	}
	cert := errorDeRed("https://a.test", &tls.CertificateVerificationError{Err: original})
	if !strings.Contains(cert.Error(), "certificado") {
		t.Errorf("cert = %q", cert)
	}
}
