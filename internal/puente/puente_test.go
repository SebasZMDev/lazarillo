package puente

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const claveBuena = "clave-de-prueba"

// montar levanta el puente en un servidor HTTP de pruebas (puerto al azar en
// 127.0.0.1). t.Cleanup registra algo que se ejecuta al terminar la prueba.
func montar(t *testing.T) (*Puente, *httptest.Server) {
	t.Helper()
	p := Nuevo(claveBuena)
	s := httptest.NewServer(p.Handler())
	t.Cleanup(s.Close)
	return p, s
}

func contexto(t *testing.T) context.Context {
	t.Helper()
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancelar)
	return ctx
}

func marcar(t *testing.T, s *httptest.Server, origen string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	c, r, err := websocket.Dial(contexto(t), s.URL+"/ext", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {origen}},
	})
	if err == nil {
		t.Cleanup(func() { c.CloseNow() })
	}
	return c, r, err
}

// extensionFalsa se conecta como lo haría la extensión y espera a que el
// puente la registre.
func extensionFalsa(t *testing.T, p *Puente, s *httptest.Server) *websocket.Conn {
	t.Helper()
	antes := p.actual()
	c, _, err := marcar(t, s, "chrome-extension://abc")
	if err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(contexto(t), c, map[string]string{"clave": claveBuena}); err != nil {
		t.Fatal(err)
	}
	// Lo primero que dice el puente es que aceptó la clave.
	var aviso struct{ Tipo string }
	if err := wsjson.Read(contexto(t), c, &aviso); err != nil || aviso.Tipo != "aceptada" {
		t.Fatalf("aviso de clave aceptada: %+v, %v", aviso, err)
	}
	for limite := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if a := p.actual(); a != nil && a != antes {
			return c
		}
		if time.Now().After(limite) {
			t.Fatal("el puente no registró la extensión")
		}
	}
}

func recibir(t *testing.T, c *websocket.Conn) Pedido {
	t.Helper()
	var p Pedido
	if err := wsjson.Read(contexto(t), c, &p); err != nil {
		t.Fatalf("la extensión no recibió el pedido: %v", err)
	}
	return p
}

type salida struct {
	estado int
	r      Respuesta
	err    error
}

// enviar hace el POST /cmd en una goroutine (hilo ligero de Go) y devuelve un
// canal por donde llegará el resultado.
func enviar(s *httptest.Server, clave, origen string, p Pedido) <-chan salida {
	ch := make(chan salida, 1)
	go func() {
		cuerpo, _ := json.Marshal(p)
		req, _ := http.NewRequest(http.MethodPost, s.URL+"/cmd", strings.NewReader(string(cuerpo)))
		req.Header.Set("Authorization", "Bearer "+clave)
		if origen != "" {
			req.Header.Set("Origin", origen)
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			ch <- salida{err: err}
			return
		}
		defer resp.Body.Close()
		o := salida{estado: resp.StatusCode}
		if resp.StatusCode == http.StatusOK {
			o.err = json.NewDecoder(resp.Body).Decode(&o.r)
		}
		ch <- o
	}()
	return ch
}

func pedido(id, url string) Pedido {
	return Pedido{ID: id, Sesion: "s1", Pasos: []Paso{{Accion: "abrir", URL: url}}}
}

func TestPedidoLlegaALaExtensionYVuelve(t *testing.T) {
	p, s := montar(t)
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "https://ejemplo.com"))

	got := recibir(t, c)
	if got.Sesion != "s1" || len(got.Pasos) != 1 || got.Pasos[0].URL != "https://ejemplo.com" {
		t.Fatalf("pedido alterado: %+v", got)
	}
	// Más de 32 KiB: el límite por defecto de la librería no alcanza para HTML.
	html := strings.Repeat("a", 100_000)
	wsjson.Write(contexto(t), c, Respuesta{ID: got.ID, Titulo: "Ejemplo",
		Resultados: []ResultadoPaso{{Accion: "texto", OK: true, HTML: html}}})

	o := <-ch
	if o.err != nil || o.estado != 200 {
		t.Fatalf("estado %d, err %v", o.estado, o.err)
	}
	if o.r.ID != "p1" || o.r.Titulo != "Ejemplo" || o.r.Error != "" || o.r.Resultados[0].HTML != html {
		t.Fatalf("respuesta inesperada: id=%q titulo=%q error=%q", o.r.ID, o.r.Titulo, o.r.Error)
	}
}

func TestNombresJSONEnMinusculas(t *testing.T) {
	b, _ := json.Marshal([]any{
		Pedido{ID: "1", Sesion: "s", Pasos: []Paso{{Accion: "a", URL: "u", Ref: "r", Texto: "t", Valor: "v", Desde: 1}}},
		Respuesta{ID: "1", URL: "u", Titulo: "t", Error: "e", Parcial: true,
			Resultados: []ResultadoPaso{{Accion: "a", OK: true, Salida: "s", HTML: "h", Error: "e"}}},
	})
	for _, k := range []string{"id", "sesion", "pasos", "accion", "url", "ref", "texto", "valor", "desde",
		"titulo", "resultados", "ok", "salida", "html", "error", "parcial"} {
		if !strings.Contains(string(b), `"`+k+`":`) {
			t.Errorf("falta la clave %q en %s", k, b)
		}
	}
}

func TestSinExtensionDaErrorClaro(t *testing.T) {
	p, s := montar(t)
	p.espera = 0
	o := <-enviar(s, claveBuena, "", pedido("p1", "https://ejemplo.com"))
	if o.err != nil || o.estado != 200 {
		t.Fatalf("estado %d, err %v", o.estado, o.err)
	}
	if o.r.ID != "p1" || !strings.Contains(o.r.Error, "extensión no conectada") {
		t.Fatalf("respuesta: %+v", o.r)
	}
}

func TestClaveIncorrectaRechazada(t *testing.T) {
	p, s := montar(t)
	for _, mala := range []string{"otra", ""} {
		if o := <-enviar(s, mala, "", pedido("p1", "x")); o.estado != 401 {
			t.Errorf("/cmd con clave %q: estado %d, quería 401", mala, o.estado)
		}
		c, _, err := marcar(t, s, "chrome-extension://abc")
		if err != nil {
			t.Fatal(err)
		}
		wsjson.Write(contexto(t), c, map[string]string{"clave": mala})
		_, _, err = c.Read(contexto(t))
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Errorf("/ext con clave %q: quería cierre por política, err = %v", mala, err)
		}
	}
	if p.actual() != nil {
		t.Error("una clave mala quedó registrada como extensión")
	}
}

func TestPuenteSinClaveRechazaTodo(t *testing.T) {
	s := httptest.NewServer(Nuevo("").Handler())
	t.Cleanup(s.Close)
	if o := <-enviar(s, "", "", pedido("p1", "x")); o.estado != 401 {
		t.Errorf("estado %d, quería 401", o.estado)
	}
}

func TestOrigenWebRechazado(t *testing.T) {
	_, s := montar(t)
	for _, origen := range []string{"https://mala.com", "null", ""} {
		_, r, err := marcar(t, s, origen)
		if err == nil || r == nil || r.StatusCode != 403 {
			t.Errorf("/ext con Origin %q: quería 403, err = %v", origen, err)
		}
	}
	// En /cmd no vale ningún Origin, ni siquiera el de una extensión.
	for _, origen := range []string{"https://mala.com", "chrome-extension://abc", "null"} {
		if o := <-enviar(s, claveBuena, origen, pedido("p1", "x")); o.estado != 403 {
			t.Errorf("/cmd con Origin %q: estado %d, quería 403", origen, o.estado)
		}
	}
}

func TestDesconexionAMitadNoSeReintenta(t *testing.T) {
	p, s := montar(t)
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "x"))
	recibir(t, c)
	c.CloseNow()

	o := <-ch
	if o.err != nil || !strings.Contains(o.r.Error, "se desconectó") || o.r.ID != "p1" {
		t.Fatalf("respuesta: %+v, err %v", o.r, o.err)
	}
	// Al reconectar no debe llegarle otra vez el pedido anterior.
	c2 := extensionFalsa(t, p, s)
	ctx, cancelar := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancelar()
	if _, b, err := c2.Read(ctx); err == nil {
		t.Fatalf("el pedido se repitió: %s", b)
	}
}

func TestRespuestasVanASuPedido(t *testing.T) {
	p, s := montar(t)
	c := extensionFalsa(t, p, s)
	// Mismo ID a propósito: dos sesiones de Claude pueden numerar igual.
	chA := enviar(s, claveBuena, "", pedido("1", "https://a"))
	chB := enviar(s, claveBuena, "", pedido("1", "https://b"))
	uno, dos := recibir(t, c), recibir(t, c)
	for _, ped := range []Pedido{dos, uno} {
		wsjson.Write(contexto(t), c, Respuesta{ID: ped.ID, URL: ped.Pasos[0].URL})
	}
	for url, ch := range map[string]<-chan salida{"https://a": chA, "https://b": chB} {
		if o := <-ch; o.err != nil || o.r.URL != url || o.r.ID != "1" {
			t.Errorf("para %s llegó %+v, err %v", url, o.r, o.err)
		}
	}
}

func TestExtensionNuevaReemplazaALaVieja(t *testing.T) {
	p, s := montar(t)
	vieja := extensionFalsa(t, p, s)
	pendiente := enviar(s, claveBuena, "", pedido("p0", "x"))
	recibir(t, vieja)

	// La vieja debe estar leyendo para enterarse del cierre.
	cierre := make(chan error, 1)
	ctx := contexto(t)
	go func() {
		_, _, err := vieja.Read(ctx)
		cierre <- err
	}()
	nueva := extensionFalsa(t, p, s)
	if err := <-cierre; websocket.CloseStatus(err) == -1 {
		t.Errorf("la vieja no recibió cierre: %v", err)
	}
	if o := <-pendiente; !strings.Contains(o.r.Error, "se desconectó") {
		t.Errorf("pedido pendiente: %+v", o.r)
	}

	ch := enviar(s, claveBuena, "", pedido("p1", "https://nueva"))
	got := recibir(t, nueva)
	wsjson.Write(contexto(t), nueva, Respuesta{ID: got.ID, Titulo: "ok"})
	if o := <-ch; o.r.Titulo != "ok" {
		t.Fatalf("respuesta: %+v", o.r)
	}
}

func TestTiempoAgotado(t *testing.T) {
	p, s := montar(t)
	p.limite = 100 * time.Millisecond
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "x"))
	recibir(t, c)
	if o := <-ch; !strings.Contains(o.r.Error, "tiempo agotado") {
		t.Fatalf("respuesta: %+v", o.r)
	}
}

func TestPingPeriodico(t *testing.T) {
	p, s := montar(t)
	p.latido = 20 * time.Millisecond
	c := extensionFalsa(t, p, s)
	for range 2 {
		_, b, err := c.Read(contexto(t))
		if err != nil || strings.TrimSpace(string(b)) != `{"tipo":"ping"}` {
			t.Fatalf("quería un ping, llegó %q, err %v", b, err)
		}
	}
}

func TestSalud(t *testing.T) {
	_, s := montar(t)
	r, err := http.Get(s.URL + "/salud")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || string(b) != "lector-web puente" {
		t.Fatalf("estado %d, cuerpo %q", r.StatusCode, b)
	}
}

// parcial es el avance que manda la extensión tras cada paso (acumulado).
func parcial(id string, acciones ...string) Respuesta {
	r := Respuesta{ID: id, Parcial: true, URL: "https://ejemplo.com", Titulo: "Ejemplo"}
	for _, a := range acciones {
		r.Resultados = append(r.Resultados, ResultadoPaso{Accion: a, OK: true})
	}
	return r
}

// conAvance comprueba que el error conserve lo que dijo el último parcial.
func conAvance(t *testing.T, o salida, errEsperado string) {
	t.Helper()
	r := o.r
	if o.err != nil || !strings.Contains(r.Error, errEsperado) || r.ID != "p1" || r.Parcial {
		t.Fatalf("respuesta: %+v, err %v", r, o.err)
	}
	if r.URL != "https://ejemplo.com" || r.Titulo != "Ejemplo" || len(r.Resultados) != 2 || r.Resultados[1].Accion != "clic" {
		t.Fatalf("se perdieron los pasos hechos: %+v", r)
	}
}

func TestDesconexionDevuelveLosPasosHechos(t *testing.T) {
	p, s := montar(t)
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "x"))
	got := recibir(t, c)
	wsjson.Write(contexto(t), c, parcial(got.ID, "abrir"))
	wsjson.Write(contexto(t), c, parcial(got.ID, "abrir", "clic"))
	c.CloseNow()

	conAvance(t, <-ch, "se desconectó")

	c2 := extensionFalsa(t, p, s)
	ctx, cancelar := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancelar()
	if _, b, err := c2.Read(ctx); err == nil {
		t.Fatalf("el pedido se repitió: %s", b)
	}
}

func TestTiempoAgotadoDevuelveLosPasosHechos(t *testing.T) {
	p, s := montar(t)
	p.limite = 300 * time.Millisecond
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "x"))
	got := recibir(t, c)
	wsjson.Write(contexto(t), c, parcial(got.ID, "abrir", "clic"))
	conAvance(t, <-ch, "tiempo agotado")
}

func TestParcialNoEsLaRespuestaFinal(t *testing.T) {
	p, s := montar(t)
	c := extensionFalsa(t, p, s)
	ch := enviar(s, claveBuena, "", pedido("p1", "x"))
	got := recibir(t, c)
	wsjson.Write(contexto(t), c, parcial(got.ID, "abrir"))
	select {
	case o := <-ch:
		t.Fatalf("el parcial se devolvió como final: %+v", o.r)
	case <-time.After(200 * time.Millisecond):
	}
	wsjson.Write(contexto(t), c, Respuesta{ID: got.ID, Titulo: "final"})
	if o := <-ch; o.r.Titulo != "final" || o.r.ID != "p1" || o.r.Parcial || o.r.Error != "" || len(o.r.Resultados) != 0 {
		t.Fatalf("respuesta: %+v", o.r)
	}
}
