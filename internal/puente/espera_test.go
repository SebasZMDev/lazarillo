package puente

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
)

// nadaMas falla si a la extensión le llega otro mensaje.
func nadaMas(t *testing.T, leer func(context.Context) ([]byte, error)) {
	t.Helper()
	ctx, cancelar := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancelar()
	if b, err := leer(ctx); err == nil {
		t.Fatalf("llegó un mensaje de más: %s", b)
	}
}

func TestEsperaALaExtensionYMandaUnaSolaVez(t *testing.T) {
	p, s := montar(t)
	p.espera = 3 * time.Second
	ch := enviar(s, claveBuena, "", pedido("p1", "https://ejemplo.com"))
	select {
	case o := <-ch:
		t.Fatalf("no esperó a la extensión: %+v", o.r)
	case <-time.After(200 * time.Millisecond):
	}
	c := extensionFalsa(t, p, s)
	got := recibir(t, c)
	wsjson.Write(contexto(t), c, Respuesta{ID: got.ID, Titulo: "ok"})
	if o := <-ch; o.r.Titulo != "ok" || o.r.Error != "" || o.r.ID != "p1" {
		t.Fatalf("respuesta: %+v", o.r)
	}
	nadaMas(t, func(ctx context.Context) ([]byte, error) { _, b, err := c.Read(ctx); return b, err })
}

func TestSinExtensionTrasEsperarDaError(t *testing.T) {
	p, s := montar(t)
	p.espera = 200 * time.Millisecond
	inicio := time.Now()
	o := <-enviar(s, claveBuena, "", pedido("p1", "x"))
	if o.r.Error != errSinExtension || o.r.ID != "p1" {
		t.Fatalf("respuesta: %+v, err %v", o.r, o.err)
	}
	if d := time.Since(inicio); d < p.espera {
		t.Fatalf("contestó antes de esperar: %v", d)
	}
}

// Si quien pidió ya se fue, el pedido no debe ejecutarse más tarde.
func TestPedidoCanceladoMientrasEsperaNoSeManda(t *testing.T) {
	p := Nuevo(claveBuena)
	p.espera = 3 * time.Second
	terminado := make(chan struct{})
	h := p.Handler()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if r.URL.Path == "/cmd" {
			close(terminado)
		}
	}))
	t.Cleanup(s.Close)

	ctx, cancelar := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancelar()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/cmd", strings.NewReader(`{"id":"p1"}`))
	req.Header.Set("Authorization", "Bearer "+claveBuena)
	if _, err := http.DefaultClient.Do(req); err == nil {
		t.Fatal("se esperaba que el cliente cancelara")
	}
	select {
	case <-terminado:
	case <-time.After(2 * time.Second):
		t.Fatal("el puente siguió esperando tras irse el cliente")
	}
	c := extensionFalsa(t, p, s)
	nadaMas(t, func(ctx context.Context) ([]byte, error) { _, b, err := c.Read(ctx); return b, err })
}

func TestElClienteEsperaMasQueElPeorCasoDelPuente(t *testing.T) {
	p := Nuevo(claveBuena)
	if p.espera != 35*time.Second {
		t.Errorf("espera = %v, quería 35s", p.espera)
	}
	if peor := p.espera + esperaEnvio + p.limite; esperaPedido <= peor {
		t.Errorf("esperaPedido %v no supera el peor caso %v", esperaPedido, peor)
	}
}
