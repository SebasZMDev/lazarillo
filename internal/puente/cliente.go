package puente

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Direccion es donde escucha el puente: solo la propia máquina.
const Direccion = "127.0.0.1:47600"

const saludo = "lector-web puente" // cuerpo de /salud

const (
	// En Windows un puerto cerrado tarda unos 2 s en rechazar la conexión.
	esperaSalud    = 4 * time.Second
	esperaArranque = 10 * time.Second
	// Debe superar el peor caso del puente (35 s esperando a la extensión + 10 s
	// de envío + 90 s de límite) para recibir su propio error.
	esperaPedido     = 150 * time.Second
	esperaCabeceras  = 10 * time.Second
	pausaEntreSondas = 100 * time.Millisecond
)

// LeerOCrearClave devuelve la clave de emparejamiento guardada en dir/clave y
// la crea (32 bytes al azar, en hex) si todavía no existe.
func LeerOCrearClave(dir string) (string, error) {
	ruta := filepath.Join(dir, "clave")
	clave, err := leerClave(ruta)
	// errors.Is pregunta si el error es (o envuelve) ese error concreto.
	if !errors.Is(err, fs.ErrNotExist) {
		return clave, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	azar := make([]byte, 32)
	rand.Read(azar) // crypto/rand: nunca devuelve error

	// Se escribe en un archivo temporal y luego se enlaza con su nombre final.
	// os.Link falla si «clave» ya existe, así que si dos procesos la crean a la
	// vez gana uno solo y nadie ve un archivo a medias.
	tmp, err := os.CreateTemp(dir, "clave-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(hex.EncodeToString(azar))
	// errors.Join junta los dos errores; es nil si ambos lo son.
	if err := errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	if err := os.Link(tmp.Name(), ruta); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return leerClave(ruta)
}

func leerClave(ruta string) (string, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return "", err
	}
	clave := strings.TrimSpace(string(b))
	if b, err := hex.DecodeString(clave); err != nil || len(b) != 32 {
		// No se pisa: la extensión podría tener copiada esa clave.
		return "", fmt.Errorf("la clave de %s está dañada: borra el archivo para crear otra y cópiala de nuevo en la extensión", ruta)
	}
	return clave, nil
}

// Cliente manda pedidos al puente desde el proceso MCP.
type Cliente struct {
	Base  string // p. ej. "http://127.0.0.1:47600"
	Clave string
	// Un campo puede guardar una función: así las pruebas ponen una falsa.
	Arrancar func() error // lanza el puente cuando no hay ninguno
}

var errPuertoAjeno = errors.New("el puerto del puente lo está usando otro programa (no es lector-web): ciérralo y vuelve a intentar")

// Enviar se asegura de que haya un puente y le manda el pedido una sola vez.
// No reintenta: repetir un clic o un envío puede hacer daño.
func (c *Cliente) Enviar(ctx context.Context, p Pedido) (Respuesta, error) {
	var r Respuesta
	if err := c.asegurar(ctx); err != nil {
		return r, err
	}
	cuerpo, err := json.Marshal(p)
	if err != nil {
		return r, err
	}
	pet, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+"/cmd", bytes.NewReader(cuerpo))
	if err != nil {
		return r, err
	}
	pet.Header.Set("Authorization", "Bearer "+c.Clave)
	pet.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: esperaPedido}).Do(pet)
	if err != nil {
		// %w envuelve el error original para que errors.Is siga viéndolo.
		return r, fmt.Errorf("falló la comunicación con el puente (algunos pasos pueden haberse hecho): %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return r, fmt.Errorf("el puente rechazó el pedido (%s): %s", res.Status, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return r, fmt.Errorf("respuesta ilegible del puente: %w", err)
	}
	return r, nil
}

// asegurar arranca el puente si nadie contesta y espera a que responda.
func (c *Cliente) asegurar(ctx context.Context) error {
	hay, err := sondear(ctx, c.Base)
	if hay || err != nil {
		return err
	}
	if c.Arrancar == nil {
		return errors.New("el puente no está en marcha")
	}
	if err := c.Arrancar(); err != nil {
		return fmt.Errorf("no se pudo arrancar el puente: %w", err)
	}
	limite := time.Now().Add(esperaArranque)
	for time.Now().Before(limite) {
		hay, err := sondear(ctx, c.Base)
		if hay || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pausaEntreSondas):
		}
	}
	return errors.New("el puente no respondió tras arrancarlo: prueba «lector-web puente» en una consola para ver el error")
}

// sondear pregunta por /salud. Devuelve (true, nil) si es nuestro puente,
// (false, nil) si no hay nadie escuchando y un error en cualquier otro caso.
// No manda la clave, para no regalársela a un programa ajeno.
func sondear(ctx context.Context, base string) (bool, error) {
	pet, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/salud", nil)
	if err != nil {
		return false, err
	}
	res, err := (&http.Client{Timeout: esperaSalud}).Do(pet)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		// errors.As busca un error de ese tipo y lo copia en la variable.
		// Op "dial" significa que ni siquiera se pudo conectar.
		var red *net.OpError
		if errors.As(err, &red) && red.Op == "dial" {
			return false, nil
		}
		return false, errPuertoAjeno
	}
	defer res.Body.Close()
	cuerpo, err := io.ReadAll(io.LimitReader(res.Body, 64))
	if err != nil || res.StatusCode != http.StatusOK || string(cuerpo) != saludo {
		return false, errPuertoAjeno
	}
	return true, nil
}

// Servir atiende el puente en direccion hasta que se cancele ctx. Si ahí ya hay
// otro puente de lector-web, devuelve nil sin hacer nada.
func Servir(ctx context.Context, direccion, clave string) error {
	escucha, err := net.Listen("tcp", direccion)
	if err != nil {
		hay, errSonda := sondear(ctx, "http://"+direccion)
		if hay {
			log.Print("puente: ya hay uno en marcha")
			return nil
		}
		if errSonda != nil {
			return fmt.Errorf("%s: %w", direccion, errSonda)
		}
		return fmt.Errorf("no se pudo escuchar en %s: %w", direccion, err)
	}
	// Solo se limita la lectura de las cabeceras: un límite de lectura o de
	// escritura total cortaría el WebSocket o la espera larga de /cmd.
	s := &http.Server{Handler: Nuevo(clave).Handler(), ReadHeaderTimeout: esperaCabeceras}
	// AfterFunc ejecuta la función cuando se cancele el contexto.
	defer context.AfterFunc(ctx, func() { s.Close() })()
	log.Printf("puente: escuchando en %s", direccion)
	if err := s.Serve(escucha); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
