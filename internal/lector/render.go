package lector

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

const (
	timeoutNavegacion = 20 * time.Second
	intervaloEstable  = 500 * time.Millisecond
	topeEstable       = 10 * time.Second
	// timeoutEval limita cada consulta a la página: si el JavaScript la tiene
	// ocupada (un bucle infinito), la consulta no vuelve nunca.
	timeoutEval = 2 * time.Second
	// timeoutArranque limita cuánto se espera a que Chrome abra.
	timeoutArranquePorDefecto = 20 * time.Second
	// timeoutTotalPorDefecto es el máximo de una lectura completa en Chrome.
	timeoutTotalPorDefecto = timeoutNavegacion + topeEstable + 5*time.Second

	jsLargoTextoVisible = `() => document.body ? document.body.innerText.length : 0`
	// jsEstadoHTTP lee el código HTTP del documento principal (Chrome 109+).
	jsEstadoHTTP = `() => { const n = performance.getEntriesByType('navigation')[0]; return n && n.responseStatus ? n.responseStatus : 0 }`
)

// ErrChromeNoEncontrado indica que no hay un Chrome instalado que usar.
var ErrChromeNoEncontrado = errors.New("no encontré Chrome instalado; instala Google Chrome")

// errNavegadorCaido marca que la conexión con Chrome se perdió (se cerró o
// lo mataron). Renderizar lo usa para relanzarlo una vez.
type errNavegadorCaido struct{ causa error }

func (e *errNavegadorCaido) Error() string {
	return "Chrome se cerró inesperadamente: " + e.causa.Error()
}

// Unwrap deja que errors.Is/As miren el error original.
func (e *errNavegadorCaido) Unwrap() error { return e.causa }

// Renderizador abre páginas en un Chrome headless que lanza la primera vez
// que hace falta y reutiliza entre llamadas.
type Renderizador struct {
	// sync.Mutex evita que dos goroutines lancen Chrome a la vez.
	mu           sync.Mutex
	lanzador     *launcher.Launcher
	navegador    *rod.Browser
	timeoutTotal time.Duration
	// timeoutArranque y lanzar son campos para que las pruebas los cambien.
	timeoutArranque time.Duration
	lanzar          func(*launcher.Launcher) (string, error)
}

// NuevoRenderizador no lanza nada todavía: Chrome se abre en el primer uso.
func NuevoRenderizador() *Renderizador {
	return &Renderizador{
		timeoutTotal:    timeoutTotalPorDefecto,
		timeoutArranque: timeoutArranquePorDefecto,
		lanzar:          (*launcher.Launcher).Launch,
	}
}

// conectar lanza Chrome si aún no está abierto y devuelve el navegador.
func (r *Renderizador) conectar() (*rod.Browser, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.navegador != nil {
		return r.navegador, nil
	}

	ruta, ok := launcher.LookPath()
	if !ok {
		return nil, ErrChromeNoEncontrado
	}
	l := launcher.New().Bin(ruta).Headless(true)
	u, err := r.lanzarConLimite(l)
	if err != nil {
		return nil, fmt.Errorf("abrir Chrome (%s): %w", ruta, err)
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		l.Kill()
		l.Cleanup()
		return nil, fmt.Errorf("conectar con Chrome: %w", err)
	}

	r.lanzador, r.navegador = l, b
	return b, nil
}

// lanzarConLimite abre Chrome sin esperar para siempre. No se usa un contexto
// en el lanzador porque Chrome debe seguir vivo después de esta llamada.
func (r *Renderizador) lanzarConLimite(l *launcher.Launcher) (string, error) {
	type salida struct {
		url string
		err error
	}
	// Canal con buffer: la goroutine puede terminar aunque nadie la espere.
	fin := make(chan salida, 1)
	go func() {
		u, err := r.lanzar(l)
		fin <- salida{u, err}
	}()

	select {
	case s := <-fin:
		if s.err != nil {
			// Cleanup espera al proceso: solo sirve si llegó a arrancar.
			if l.PID() != 0 {
				l.Kill()
				l.Cleanup()
			}
		}
		return s.url, s.err
	case <-time.After(r.timeoutArranque):
		go func() {
			<-fin // si arranca tarde, se cierra
			if l.PID() != 0 {
				l.Kill()
				l.Cleanup()
			}
		}()
		return "", errors.New("Chrome no arrancó a tiempo")
	}
}

// descartar olvida un navegador caído para que el próximo uso lance otro.
// Compara con b para no tirar uno nuevo que otra goroutine ya relanzó.
func (r *Renderizador) descartar(b *rod.Browser) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.navegador != b {
		return
	}
	_ = b.Close()
	r.navegador = nil
	r.apagarLanzador()
}

// apagarLanzador mata el proceso de Chrome y borra su perfil temporal.
// Se llama con r.mu tomado.
func (r *Renderizador) apagarLanzador() {
	if r.lanzador != nil {
		r.lanzador.Kill()
		r.lanzador.Cleanup() // espera a que el proceso termine y borra la carpeta
		r.lanzador = nil
	}
}

// Renderizar abre la URL en una pestaña incógnita nueva, deja que el
// JavaScript termine de pintar y devuelve el HTML resultante. Si Chrome se
// había caído, lo relanza una vez.
func (r *Renderizador) Renderizar(ctx context.Context, url string) (Descarga, error) {
	ctx, cancelar := context.WithTimeout(ctx, r.timeoutTotal)
	defer cancelar()

	d, err := r.renderizarUnaVez(ctx, url)
	var caido *errNavegadorCaido
	if errors.As(err, &caido) {
		log.Printf("Chrome se había caído, lo vuelvo a abrir: %v", err)
		d, err = r.renderizarUnaVez(ctx, url)
	}
	return d, err
}

func (r *Renderizador) renderizarUnaVez(ctx context.Context, url string) (Descarga, error) {
	b, err := r.conectar()
	if err != nil {
		return Descarga{}, err
	}

	// Un contexto incógnito por lectura: sin cookies compartidas entre páginas.
	// Es la primera llamada a Chrome: si falla, la conexión está muerta.
	incognito, err := b.Incognito()
	if err != nil {
		r.descartar(b)
		return Descarga{}, &errNavegadorCaido{causa: err}
	}
	defer incognito.Close()

	pestana, err := incognito.Page(proto.TargetCreateTarget{})
	if err != nil {
		return Descarga{}, fmt.Errorf("abrir pestaña: %w", err)
	}
	p := pestana.Context(ctx)

	// alert(), confirm() y prompt() congelan la página hasta que alguien los
	// cierre: una goroutine los cierra apenas aparecen. Termina sola cuando
	// se cancela ctx (al salir de Renderizar).
	go p.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
		_ = proto.PageHandleJavaScriptDialog{Accept: false}.Call(p)
	})()

	nav := p.Timeout(timeoutNavegacion)
	if err := nav.Navigate(url); err != nil {
		return Descarga{}, r.tirarSiVencio(b, err, errorDeCarga(url, err))
	}
	if err := nav.WaitLoad(); err != nil {
		return Descarga{}, r.tirarSiVencio(b, err, errorDeCarga(url, err))
	}
	nav.CancelTimeout()

	// Chrome no falla con un 4xx/5xx: muestra la página de error como si nada.
	if res, err := evalConLimite(p, jsEstadoHTTP); err == nil {
		if codigo := res.Value.Int(); codigo >= 400 {
			return Descarga{}, &ErrorHTTP{Codigo: codigo, URL: url}
		}
	}

	medir := func() (int, error) {
		res, err := evalConLimite(p, jsLargoTextoVisible)
		if err != nil {
			return 0, err
		}
		return res.Value.Int(), nil
	}
	if err := esperarEstable(ctx, medir, intervaloEstable, topeEstable); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return Descarga{}, r.tirarSiVencio(b, err,
				fmt.Errorf("la página dejó bloqueado el navegador (no respondió a tiempo): %s; prueba con navegar", url))
		}
		return Descarga{}, fmt.Errorf("esperar a que la página termine de pintar: %w", err)
	}

	html, err := p.HTML()
	if err != nil {
		return Descarga{}, fmt.Errorf("leer el HTML renderizado: %w", err)
	}
	final := url
	if info, err := p.Info(); err == nil && info.URL != "" {
		final = info.URL
	}

	return Descarga{URLFinal: final, ContentType: "text/html", Cuerpo: html}, nil
}

// tirarSiVencio descarta el Chrome oculto cuando un plazo venció: una página que
// lo dejó ocupado seguiría ocupándolo en la lectura siguiente. Devuelve final.
func (r *Renderizador) tirarSiVencio(b *rod.Browser, original, final error) error {
	if errors.Is(original, context.DeadlineExceeded) {
		r.descartar(b)
	}
	return final
}

// evalConLimite ejecuta JavaScript en la página con un tiempo máximo propio.
func evalConLimite(p *rod.Page, js string) (*proto.RuntimeRemoteObject, error) {
	q := p.Timeout(timeoutEval)
	defer q.CancelTimeout()
	return q.Eval(js)
}

func errorDeCarga(url string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		// Puede ser una página lenta o un JavaScript que dejó bloqueado el
		// navegador antes del evento load: desde aquí no se distinguen.
		return fmt.Errorf("la página no terminó de cargar en Chrome a tiempo (es muy lenta o dejó bloqueado el navegador); prueba con navegar: %s", url)
	}
	return fmt.Errorf("cargar %s en Chrome: %w", url, err)
}

// Cerrar cierra Chrome si se llegó a abrir y borra su perfil temporal.
// Se puede llamar siempre.
func (r *Renderizador) Cerrar() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var err error
	if r.navegador != nil {
		err = r.navegador.Close()
		r.navegador = nil
	}
	r.apagarLanzador()
	return err
}

// esperarEstable llama a medir cada intervalo hasta que dos lecturas seguidas
// den el mismo valor mayor que cero. Al llegar al tope devuelve nil: se usa
// lo que haya (páginas con relojes o scroll infinito nunca se quedan quietas).
func esperarEstable(ctx context.Context, medir func() (int, error), intervalo, tope time.Duration) error {
	limite := time.After(tope)
	anterior, err := medir()
	if err != nil {
		return err
	}
	for {
		// select espera al primero de varios canales que tenga algo listo.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-limite:
			return nil
		case <-time.After(intervalo):
		}

		actual, err := medir()
		if err != nil {
			return err
		}
		if actual == anterior && actual > 0 {
			return nil
		}
		anterior = actual
	}
}
