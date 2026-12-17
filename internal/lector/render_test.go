package lector

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
)

func TestEsperarEstable_DosLecturasIguales(t *testing.T) {
	valores := []int{10, 50, 120, 120, 999}
	llamadas := 0
	medir := func() (int, error) {
		v := valores[llamadas]
		llamadas++
		return v, nil
	}

	err := esperarEstable(context.Background(), medir, time.Millisecond, time.Second)
	if err != nil {
		t.Fatalf("esperarEstable: %v", err)
	}
	if llamadas != 4 {
		t.Errorf("llamadas = %d, quería 4", llamadas)
	}
}

func TestEsperarEstable_CeroNoCuentaComoEstable(t *testing.T) {
	// Una página que aún no pinta nada mide 0 varias veces seguidas: no es «estable».
	valores := []int{0, 0, 0, 80, 80, 999}
	llamadas := 0
	medir := func() (int, error) {
		v := valores[llamadas]
		llamadas++
		return v, nil
	}

	if err := esperarEstable(context.Background(), medir, time.Millisecond, time.Second); err != nil {
		t.Fatalf("esperarEstable: %v", err)
	}
	if llamadas != 5 {
		t.Errorf("llamadas = %d, quería 5", llamadas)
	}
}

func TestEsperarEstable_NuncaSeEstabiliza(t *testing.T) {
	n := 0
	medir := func() (int, error) { n++; return n, nil }

	inicio := time.Now()
	err := esperarEstable(context.Background(), medir, 10*time.Millisecond, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("al llegar al tope no debe ser error: %v", err)
	}
	if d := time.Since(inicio); d >= 300*time.Millisecond {
		t.Errorf("tardó %v, quería < 300ms", d)
	}
}

func TestEsperarEstable_ErrorDeMedicion(t *testing.T) {
	falla := errors.New("pestaña cerrada")
	medir := func() (int, error) { return 0, falla }

	err := esperarEstable(context.Background(), medir, time.Millisecond, time.Second)
	if !errors.Is(err, falla) {
		t.Errorf("err = %v, quería %v", err, falla)
	}
}

func TestRenderizar_ContenidoInsertadoPorJS(t *testing.T) {
	if testing.Short() {
		t.Skip("abre Chrome; se salta con -short")
	}
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("Chrome no está instalado")
	}

	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><body><div id="app"></div><script>
setTimeout(function () {
  document.getElementById('app').innerHTML =
    '<article><h1>Hola JS</h1><p>' + 'contenido generado '.repeat(30) + '</p></article>';
}, 300);
</script></body></html>`))
	})

	r := NuevoRenderizador()
	defer r.Cerrar()

	d, err := r.Renderizar(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Renderizar: %v", err)
	}
	if !strings.Contains(d.Cuerpo, "Hola JS") || !strings.Contains(d.Cuerpo, "contenido generado") {
		t.Errorf("el HTML no tiene lo que insertó el JavaScript:\n%s", d.Cuerpo)
	}
	if d.ContentType != "text/html" {
		t.Errorf("ContentType = %q", d.ContentType)
	}
}

func TestCerrar_SinLanzar(t *testing.T) {
	if err := NuevoRenderizador().Cerrar(); err != nil {
		t.Errorf("Cerrar sin lanzar: %v", err)
	}
}

// necesitaChrome salta la prueba con -short o si no hay Chrome.
func necesitaChrome(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("abre Chrome; se salta con -short")
	}
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("Chrome no está instalado")
	}
}

const textoLargo = "contenido de la página que ya está pintado y es largo. "

func TestRenderizar_AlertNoBloquea(t *testing.T) {
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><body><p>` + strings.Repeat(textoLargo, 10) +
			`</p><script>setTimeout(function(){ alert('hola'); }, 100);</script></body></html>`))
	})
	r := NuevoRenderizador()
	defer r.Cerrar()

	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	d, err := r.Renderizar(ctx, srv.URL)
	if err != nil {
		t.Fatalf("un alert() no debe colgar el render: %v", err)
	}
	if !strings.Contains(d.Cuerpo, "ya está pintado") {
		t.Errorf("falta el contenido:\n%s", d.Cuerpo)
	}
}

func TestRenderizar_JSOcupadoTieneLimite(t *testing.T) {
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><body><p>` + strings.Repeat(textoLargo, 10) +
			`</p><script>setTimeout(function(){ while (true) {} }, 100);</script></body></html>`))
	})
	r := NuevoRenderizador()
	r.timeoutTotal = 6 * time.Second
	defer r.Cerrar()

	ctx, cancelar := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelar()
	inicio := time.Now()
	_, err := r.Renderizar(ctx, srv.URL)
	if err == nil {
		t.Fatal("una página que bloquea el navegador debe dar error")
	}
	if d := time.Since(inicio); d > 12*time.Second {
		t.Errorf("tardó %v; el límite total era 6s", d)
	}
	if !strings.Contains(err.Error(), "bloque") {
		t.Errorf("err = %v, quería un mensaje en español sobre la página bloqueada", err)
	}
}

func TestRenderizar_ChromeCaidoSeRelanza(t *testing.T) {
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><body><p>` + strings.Repeat(textoLargo, 10) + `</p></body></html>`))
	})
	r := NuevoRenderizador()
	defer r.Cerrar()

	if _, err := r.Renderizar(context.Background(), srv.URL); err != nil {
		t.Fatalf("primer render: %v", err)
	}
	r.lanzador.Kill() // simula que Chrome se cayó; r.navegador queda apuntando a nada
	time.Sleep(time.Second)

	ctx, cancelar := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelar()
	if _, err := r.Renderizar(ctx, srv.URL); err != nil {
		t.Fatalf("tras caerse Chrome debía relanzarse: %v", err)
	}
}

func TestRenderizar_Error403EsErrorHTTP(t *testing.T) {
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`<html><body><h1>Acceso bloqueado</h1><p>` + strings.Repeat(textoLargo, 10) + `</p></body></html>`))
	})
	r := NuevoRenderizador()
	defer r.Cerrar()

	_, err := r.Renderizar(context.Background(), srv.URL)
	var errHTTP *ErrorHTTP
	if !errors.As(err, &errHTTP) || errHTTP.Codigo != 403 {
		t.Fatalf("err = %v, quería *ErrorHTTP con Codigo 403", err)
	}
}

func TestCerrar_BorraPerfilTemporal(t *testing.T) {
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><body><p>` + strings.Repeat(textoLargo, 10) + `</p></body></html>`))
	})
	r := NuevoRenderizador()
	if _, err := r.Renderizar(context.Background(), srv.URL); err != nil {
		t.Fatalf("Renderizar: %v", err)
	}
	perfil := r.lanzador.Get(flags.UserDataDir)
	if perfil == "" {
		t.Fatal("no se pudo leer la carpeta de perfil")
	}

	if err := r.Cerrar(); err != nil {
		t.Fatalf("Cerrar: %v", err)
	}
	if _, err := os.Stat(perfil); !os.IsNotExist(err) {
		t.Errorf("la carpeta de perfil %s sigue existiendo (err = %v)", perfil, err)
	}
}

func TestRenderizar_JSOcupadoAntesDeCargar(t *testing.T) {
	// El bucle corre antes del evento load: la espera de carga nunca termina.
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<html><body><p>hola</p><script>while (true) {}</script></body></html>`))
	})
	r := NuevoRenderizador()
	r.timeoutTotal = 6 * time.Second
	defer r.Cerrar()

	inicio := time.Now()
	_, err := r.Renderizar(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("quería error")
	}
	if d := time.Since(inicio); d > 12*time.Second {
		t.Errorf("tardó %v; el límite total era 6s", d)
	}
	if !strings.Contains(err.Error(), "bloque") || strings.Contains(err.Error(), "20s") {
		t.Errorf("err = %v, quería un mensaje que hable de bloqueo y no de 20s", err)
	}
}

func TestRenderizar_TrasUnCuelgueSeTiraElChrome(t *testing.T) {
	// Una página que dejó el navegador ocupado no debe seguir estorbando después.
	necesitaChrome(t)
	srv := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/bucle" {
			w.Write([]byte(`<html><body><p>hola</p><script>while (true) {}</script></body></html>`))
			return
		}
		w.Write([]byte(`<html><body><p>` + strings.Repeat(textoLargo, 10) + `</p></body></html>`))
	})
	r := NuevoRenderizador()
	r.timeoutTotal = 6 * time.Second
	defer r.Cerrar()

	_, err := r.Renderizar(context.Background(), srv.URL+"/bucle")
	if err == nil || !strings.Contains(err.Error(), "navegar") {
		t.Fatalf("err = %v, quería error que sugiera navegar", err)
	}
	r.mu.Lock()
	quedo := r.navegador != nil
	r.mu.Unlock()
	if quedo {
		t.Error("el Chrome que se colgó debía descartarse")
	}

	r.timeoutTotal = 30 * time.Second
	if _, err := r.Renderizar(context.Background(), srv.URL+"/normal"); err != nil {
		t.Fatalf("la lectura siguiente debía funcionar: %v", err)
	}
}
