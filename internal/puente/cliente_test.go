package puente

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestClaveSeCreaUnaSolaVez(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lector-web") // aún no existe

	// Varias a la vez (como dos procesos arrancando): todas ven la misma.
	claves := make([]string, 8)
	var grupo sync.WaitGroup // espera a que terminen todas las goroutines
	for i := range claves {
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			c, err := LeerOCrearClave(dir)
			if err != nil {
				t.Error(err)
			}
			claves[i] = c
		}()
	}
	grupo.Wait()

	if len(claves[0]) != 64 || strings.Trim(claves[0], "0123456789abcdef") != "" {
		t.Fatalf("la clave no son 32 bytes en hex: %q", claves[0])
	}
	despues, err := LeerOCrearClave(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(claves, despues) {
		if c != claves[0] {
			t.Fatalf("claves distintas: %q y %q", c, claves[0])
		}
	}
	entradas, err := os.ReadDir(dir)
	if err != nil || len(entradas) != 1 || entradas[0].Name() != "clave" {
		t.Fatalf("en la carpeta solo debe quedar «clave»: %v %v", entradas, err)
	}
}

func TestClaveDanadaNoSePisa(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, "clave")
	if err := os.WriteFile(ruta, []byte("basura"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LeerOCrearClave(dir); err == nil {
		t.Fatal("se esperaba error")
	}
	if b, _ := os.ReadFile(ruta); string(b) != "basura" {
		t.Fatalf("se sobrescribió: %q", b)
	}
}

// direccionLibre pide un puerto cualquiera al sistema y lo suelta.
func direccionLibre(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// sinEspera es un puente que no aguarda a que se conecte la extensión.
func sinEspera(clave string) *Puente {
	p := Nuevo(clave)
	p.espera = 0
	return p
}

// arranqueFalso imita a «lector-web puente»: levanta un httptest en esa
// dirección; si ya está ocupada, no hace nada.
func arranqueFalso(t *testing.T, dir string, veces *atomic.Int32) func() error {
	return func() error {
		veces.Add(1)
		l, err := net.Listen("tcp", dir)
		if err != nil {
			return nil
		}
		s := httptest.NewUnstartedServer(sinEspera("secreta").Handler())
		s.Listener.Close()
		s.Listener = l
		s.Start()
		t.Cleanup(s.Close)
		return nil
	}
}

// Sin extensión conectada el puente contesta errSinExtension: sirve para saber
// que el pedido llegó.
func comprobarEntrega(t *testing.T, c *Cliente, id string) {
	t.Helper()
	r, err := c.Enviar(context.Background(), Pedido{ID: id})
	if err != nil {
		t.Error(err)
		return
	}
	if r.ID != id || r.Error != errSinExtension {
		t.Errorf("respuesta inesperada: %+v", r)
	}
}

func TestClienteArrancaElPuenteSiNoResponde(t *testing.T) {
	dir := direccionLibre(t)
	var veces atomic.Int32 // contador seguro entre goroutines
	c := &Cliente{Base: "http://" + dir, Clave: "secreta", Arrancar: arranqueFalso(t, dir, &veces)}
	comprobarEntrega(t, c, "1")
	if veces.Load() != 1 {
		t.Fatalf("arranques: %d", veces.Load())
	}
}

func TestDosArranquesSimultaneos(t *testing.T) {
	dir := direccionLibre(t)
	var veces atomic.Int32
	var grupo sync.WaitGroup
	for _, id := range []string{"a", "b"} {
		c := &Cliente{Base: "http://" + dir, Clave: "secreta", Arrancar: arranqueFalso(t, dir, &veces)}
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			comprobarEntrega(t, c, id)
		}()
	}
	grupo.Wait()
}

func TestNoArrancaSiYaResponde(t *testing.T) {
	s := httptest.NewServer(sinEspera("secreta").Handler())
	defer s.Close()
	c := &Cliente{Base: s.URL, Clave: "secreta", Arrancar: func() error {
		t.Error("no debía arrancar")
		return errors.New("no")
	}}
	comprobarEntrega(t, c, "1")
}

func TestClienteClaveDistinta(t *testing.T) {
	s := httptest.NewServer(Nuevo("secreta").Handler())
	defer s.Close()
	c := &Cliente{Base: s.URL, Clave: "otra"}
	_, err := c.Enviar(context.Background(), Pedido{ID: "1"})
	if err == nil || !strings.Contains(err.Error(), "clave incorrecta") {
		t.Fatalf("error: %v", err)
	}
}

func TestPuertoOcupadoPorOtroPrograma(t *testing.T) {
	var recibioPedido atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Header.Get("Authorization") != "" {
			recibioPedido.Store(true)
		}
		io.WriteString(w, "soy otra cosa")
	}))
	defer s.Close()

	c := &Cliente{Base: s.URL, Clave: "secreta", Arrancar: func() error {
		t.Error("no debía arrancar")
		return nil
	}}
	_, err := c.Enviar(context.Background(), Pedido{ID: "1"})
	if err == nil || !strings.Contains(err.Error(), "otro programa") {
		t.Fatalf("cliente: %v", err)
	}
	if recibioPedido.Load() {
		t.Fatal("se le mandó el pedido o la clave a un programa ajeno")
	}

	err = Servir(context.Background(), s.Listener.Addr().String(), "secreta")
	if err == nil || !strings.Contains(err.Error(), "otro programa") {
		t.Fatalf("servir: %v", err)
	}
}

func TestServirYSegundoPuenteSaleSinError(t *testing.T) {
	dir := direccionLibre(t)
	ctx, parar := context.WithCancel(context.Background())
	defer parar()
	fin := make(chan error, 1)
	go func() { fin <- Servir(ctx, dir, "secreta") }()

	c := &Cliente{Base: "http://" + dir, Clave: "secreta", Arrancar: func() error { return nil }}
	// Basta con que responda: mandar un pedido haría esperar a la extensión.
	if err := c.asegurar(ctx); err != nil {
		t.Fatal(err)
	}

	if err := Servir(ctx, dir, "secreta"); err != nil {
		t.Fatalf("el segundo puente debía salir sin error: %v", err)
	}
	parar()
	select {
	case err := <-fin:
		if err != nil {
			t.Fatalf("al cancelar: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Servir no terminó al cancelar")
	}
}
