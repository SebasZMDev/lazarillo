package lector

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

const (
	agenteUsuario    = "Mozilla/5.0 (compatible; lector-web/0.1)"
	maxBytesDescarga = 5 << 20 // 5 MB: el operador << desplaza bits (5 * 2^20)
	timeoutDescarga  = 15 * time.Second
)

// Descarga es lo que se obtuvo de una URL, ya en UTF-8.
type Descarga struct {
	URLFinal    string // tras seguir redirecciones
	ContentType string // sin parámetros: "text/html", no "text/html; charset=..."
	Cuerpo      string
	Cortada     bool // la respuesta pasaba de maxBytesDescarga
}

// ErrorHTTP indica que el servidor respondió con un código 4xx o 5xx.
type ErrorHTTP struct {
	Codigo int
	URL    string
}

// Error hace que *ErrorHTTP cumpla la interfaz error. En Go las interfaces se
// cumplen solas: basta con tener los métodos, no hace falta declarar "implements".
func (e *ErrorHTTP) Error() string {
	return fmt.Sprintf("la página respondió HTTP %d: %s", e.Codigo, e.URL)
}

// ErrTipoNoSoportado se devuelve para contenido que no es HTML, texto ni JSON.
var ErrTipoNoSoportado = errors.New("tipo de contenido no soportado (solo HTML, texto y JSON)")

// tiposAceptados usa un map como conjunto: struct{} no ocupa memoria.
var tiposAceptados = map[string]struct{}{
	"text/html":             {},
	"application/xhtml+xml": {},
	"text/plain":            {},
	"application/json":      {},
}

// NuevoClienteHTTP devuelve el cliente que usa Descargar.
func NuevoClienteHTTP() *http.Client {
	return &http.Client{Timeout: timeoutDescarga}
}

// Descargar hace un GET simple, sin ejecutar JavaScript.
func Descargar(ctx context.Context, cliente *http.Client, url string) (Descarga, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Descarga{}, fmt.Errorf("armar la petición: %w", err)
	}
	req.Header.Set("User-Agent", agenteUsuario)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,application/json;q=0.9,*/*;q=0.5")

	resp, err := cliente.Do(req)
	if err != nil {
		return Descarga{}, errorDeRed(url, err)
	}
	// defer ejecuta esto al salir de la función, pase lo que pase.
	defer resp.Body.Close()

	final := resp.Request.URL.String()
	if resp.StatusCode >= 400 {
		return Descarga{}, &ErrorHTTP{Codigo: resp.StatusCode, URL: final}
	}

	limitado := bufio.NewReader(io.LimitReader(resp.Body, maxBytesDescarga+1))
	cabecera := resp.Header.Get("Content-Type")
	if cabecera == "" {
		// Sin cabecera, se adivina por los primeros bytes.
		inicio, _ := limitado.Peek(512)
		cabecera = http.DetectContentType(inicio)
	}
	tipo, _, err := mime.ParseMediaType(cabecera)
	if err != nil {
		return Descarga{}, fmt.Errorf("%w: %q", ErrTipoNoSoportado, cabecera)
	}
	if _, ok := tiposAceptados[tipo]; !ok {
		return Descarga{}, fmt.Errorf("%w: %s", ErrTipoNoSoportado, tipo)
	}

	crudo, err := io.ReadAll(limitado)
	if err != nil {
		return Descarga{}, errorDeRed(url, err)
	}
	// Se pide un byte de más para saber si hubo que cortar.
	cortada := len(crudo) > maxBytesDescarga
	if cortada {
		crudo = sinRunaPartida(crudo[:maxBytesDescarga])
	}
	cuerpo, err := aUTF8(crudo, tipo, cabecera)
	if err != nil {
		return Descarga{}, fmt.Errorf("decodificar el texto: %w", err)
	}

	return Descarga{URLFinal: final, ContentType: tipo, Cuerpo: cuerpo, Cortada: cortada}, nil
}

// errorDeRed explica en castellano los fallos más comunes. %w conserva el
// error original para errors.Is/As.
func errorDeRed(url string, err error) error {
	var dns *net.DNSError
	var red net.Error
	var op *net.OpError
	var cert *tls.CertificateVerificationError
	motivo := "falló la conexión"
	switch {
	case errors.As(err, &cert):
		motivo = "el certificado de seguridad de la página no es válido"
	case errors.As(err, &dns) && dns.IsNotFound:
		motivo = "no encontré el dominio"
	case errors.As(err, &red) && red.Timeout():
		motivo = "la página tardó demasiado en responder"
	case errors.As(err, &op) && op.Op == "dial":
		motivo = "no se pudo conectar con el servidor"
	}
	return &errorRed{mensaje: fmt.Sprintf("%s (%s)", motivo, url), causa: err}
}

// errorRed muestra solo el mensaje en castellano; Unwrap deja la causa a mano
// para errors.Is/As.
type errorRed struct {
	mensaje string
	causa   error
}

func (e *errorRed) Error() string { return e.mensaje }
func (e *errorRed) Unwrap() error { return e.causa }

// sinRunaPartida quita del final los bytes de un carácter UTF-8 que quedó a
// medias; si no, el texto dejaría de ser UTF-8 válido.
func sinRunaPartida(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

// aUTF8 convierte el cuerpo a UTF-8. El JSON siempre es UTF-8 (RFC 8259).
// Si ni la cabecera ni una marca BOM fijan la codificación, y los bytes ya son
// UTF-8 válido, se dejan tal cual: charset solo mira el primer KB y, si es
// ASCII, adivinaría windows-1252 y rompería las tildes que vengan después.
func aUTF8(crudo []byte, tipo, cabecera string) (string, error) {
	if tipo == "application/json" {
		return string(crudo), nil
	}
	cod, _, seguro := charset.DetermineEncoding(crudo, cabecera)
	if !seguro && utf8.Valid(crudo) {
		return string(crudo), nil
	}
	b, err := cod.NewDecoder().Bytes(crudo)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
