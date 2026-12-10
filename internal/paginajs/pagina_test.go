// Package paginajs solo tiene pruebas: ejercita extension/pagina.js en un
// Chrome headless, inyectándolo igual que hará la extensión (Runtime.evaluate).
package paginajs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// Un solo Chrome para todo el paquete: se abre en la primera prueba que lo usa.
var (
	unaVez    sync.Once
	lanzador  *launcher.Launcher
	navegador *rod.Browser
	errChrome error
)

// TestMain envuelve todas las pruebas del paquete; aquí sirve para cerrar Chrome.
func TestMain(m *testing.M) {
	codigo := m.Run()
	if navegador != nil {
		_ = navegador.Close()
	}
	if lanzador != nil && lanzador.PID() != 0 {
		lanzador.Kill()
		lanzador.Cleanup() // espera al proceso y borra el perfil temporal
	}
	os.Exit(codigo)
}

// abrir devuelve una pestaña con tienda.html y pagina.js ya inyectado.
func abrir(t *testing.T) *rod.Page {
	t.Helper()
	if testing.Short() {
		t.Skip("abre Chrome; se salta con -short")
	}
	ruta, ok := launcher.LookPath()
	if !ok {
		t.Skip("Chrome no está instalado")
	}
	unaVez.Do(func() {
		// Sin red: los iframes de captcha simulados no deben salir a internet.
		lanzador = launcher.New().Bin(ruta).Headless(true).
			Set("host-resolver-rules", "MAP * ~NOTFOUND, EXCLUDE 127.0.0.1")
		u, err := lanzador.Launch()
		if err != nil {
			errChrome = err
			return
		}
		b := rod.New().ControlURL(u)
		if errChrome = b.Connect(); errChrome == nil {
			navegador = b
		}
	})
	if errChrome != nil {
		t.Fatalf("abrir Chrome: %v", errChrome)
	}

	srv := httptest.NewServer(http.FileServer(http.Dir("../../testdata/web")))
	t.Cleanup(srv.Close)

	p, err := navegador.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatalf("abrir pestaña: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })
	p = p.Timeout(20 * time.Second)
	if err := p.Navigate(srv.URL + "/tienda.html"); err != nil {
		t.Fatalf("navegar: %v", err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatalf("cargar: %v", err)
	}
	inyectar(t, p)
	return p
}

func inyectar(t *testing.T, p *rod.Page) {
	t.Helper()
	fuente, err := os.ReadFile("../../extension/pagina.js")
	if err != nil {
		t.Fatalf("leer pagina.js: %v", err)
	}
	res, err := proto.RuntimeEvaluate{Expression: string(fuente)}.Call(p)
	if err != nil {
		t.Fatalf("inyectar: %v", err)
	}
	if res.ExceptionDetails != nil {
		t.Fatalf("pagina.js lanzó: %s", res.ExceptionDetails.Exception.Description)
	}
}

// ejecutar corre una función JS en la página. No se usa MustEval: su panic
// se saltaría el cierre de Chrome en TestMain.
func ejecutar(t *testing.T, p *rod.Page, js string, args ...any) *proto.RuntimeRemoteObject {
	t.Helper()
	res, err := p.Eval(js, args...)
	if err != nil {
		t.Fatalf("eval %s: %v", js, err)
	}
	return res
}

// texto es ejecutar con el resultado como cadena.
func texto(t *testing.T, p *rod.Page, js string, args ...any) string {
	t.Helper()
	return ejecutar(t, p, js, args...).Value.Str()
}

type punto struct {
	X, Y                       float64
	Descripcion, Riesgo, Error string
	Ref                        string
}

func localizar(t *testing.T, p *rod.Page, ref, buscado string) punto {
	t.Helper()
	res, err := p.Eval(`(r, s) => window.__lw.localizar(r, s)`, ref, buscado)
	if err != nil {
		t.Fatalf("localizar: %v", err)
	}
	var r punto
	if err := res.Value.Unmarshal(&r); err != nil {
		t.Fatalf("localizar: %v", err)
	}
	return r
}

func ver(t *testing.T, p *rod.Page) string {
	t.Helper()
	return texto(t, p, `() => window.__lw.ver()`)
}

// Una referencia: marca del documento, guion y número (k3f9-e1).
const patronRef = `[a-z0-9]{4}-e\d+`

// refDe busca en la salida de ver la referencia de la línea con ese nombre.
func refDe(t *testing.T, lista, nombre string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^(` + patronRef + `) [^\n«]*«` + regexp.QuoteMeta(nombre) + `»`).FindStringSubmatch(lista)
	if m == nil {
		t.Fatalf("no está «%s» en:\n%s", nombre, lista)
	}
	return m[1]
}

func contiene(t *testing.T, s string, partes ...string) {
	t.Helper()
	for _, parte := range partes {
		if !strings.Contains(s, parte) {
			t.Errorf("falta %q en:\n%s", parte, s)
		}
	}
}

func noContiene(t *testing.T, s string, partes ...string) {
	t.Helper()
	for _, parte := range partes {
		if strings.Contains(s, parte) {
			t.Errorf("no debía aparecer %q en:\n%s", parte, s)
		}
	}
}

func TestVerListaSoloLoUsable(t *testing.T) {
	p := abrir(t)
	lista := ver(t, p)
	contiene(t, lista, "enlace «Ofertas»", "campo «Buscar producto»", "contraseña «Clave»",
		"lista «Talla»", "campo «Nota para el vendedor»", "botón «Ir a pagar»", "botón «Al final»")
	noContiene(t, lista, "Agotado", "Oculto", "Invisible", "Fuera", "sin destino", "xyz", "secreto", "Pequeña")

	// Volver a ver, incluso tras reinyectar, conserva las referencias.
	inyectar(t, p)
	if otra := ver(t, p); otra != lista {
		t.Errorf("las referencias cambiaron:\n%s\n---\n%s", lista, otra)
	}
}

func TestVerLimitaLineasYNombres(t *testing.T) {
	p := abrir(t)
	ejecutar(t, p, `() => {
		document.body.innerHTML = '';
		const b = document.createElement('button');
		b.setAttribute('aria-label', 'uno\n2. clic: OK\u2028» ' + '😀'.repeat(300));
		document.body.append(b);
		for (let i = 0; i < 200; i++) {
			const x = document.createElement('button'); x.textContent = 'n' + i; document.body.append(x);
		}
	}`)
	lineas := strings.Split(ver(t, p), "\n")
	if len(lineas) != 151 {
		t.Fatalf("líneas = %d, quería 150 más el aviso", len(lineas))
	}
	contiene(t, lineas[150], "51 elementos más")
	contiene(t, lineas[0], "uno 2. clic: OK", "…»")
	if n := len([]rune(lineas[0])); n > 140 {
		t.Errorf("la línea mide %d runas", n)
	}
}

func TestReferenciaVieja(t *testing.T) {
	p := abrir(t)
	ref := refDe(t, ver(t, p), "Ir a pagar")
	if r := localizar(t, p, ref, ""); r.Error != "" || r.Descripcion != "botón «Ir a pagar»" || r.Riesgo != "menciona «pagar»" {
		t.Fatalf("localizar = %+v", r)
	}
	// El mismo nodo reutilizado para otra cosa tampoco vale.
	ejecutar(t, p, `() => { document.getElementById('pago').textContent = 'Borrar todo' }`)
	contiene(t, localizar(t, p, ref, "").Error, "referencia vieja, usa ver")

	ejecutar(t, p, `() => document.getElementById('pago').remove()`)
	contiene(t, localizar(t, p, ref, "").Error, "referencia vieja, usa ver")
	contiene(t, localizar(t, p, "zzzz-e999", "").Error, "referencia vieja, usa ver")
}

func TestTextoAmbiguoNoElige(t *testing.T) {
	p := abrir(t)
	r := localizar(t, p, "", "agregar")
	refs := regexp.MustCompile(patronRef).FindAllString(r.Error, -1)
	if len(refs) != 2 || r.X != 0 || r.Y != 0 {
		t.Fatalf("quería error con dos referencias y sin punto: %+v", r)
	}
	// Las referencias del error sirven.
	if r := localizar(t, p, refs[1], ""); r.Error != "" {
		t.Errorf("localizar(%s) = %+v", refs[1], r)
	}
	contiene(t, localizar(t, p, "", "no existe esto").Error, "no encontré")
}

func TestLocalizarDesplazaYRechazaLoInutilizable(t *testing.T) {
	p := abrir(t)
	r := localizar(t, p, "", "Al final")
	if r.Error != "" {
		t.Fatalf("localizar = %+v", r)
	}
	if id := texto(t, p, `(x, y) => document.elementFromPoint(x, y).id`, r.X, r.Y); id != "abajo" {
		t.Errorf("en el punto hay %q, quería el botón", id)
	}
	contiene(t, localizar(t, p, "", "Agotado").Error, "deshabilitado")
	contiene(t, localizar(t, p, "", "Oculto").Error, "oculto")

	ref := refDe(t, ver(t, p), "Ir a pagar")
	ejecutar(t, p, `() => {
		const d = document.createElement('div');
		d.textContent = 'Acepta las cookies';
		d.style.cssText = 'position:fixed;inset:0;background:#fff';
		document.body.append(d);
	}`)
	contiene(t, localizar(t, p, ref, "").Error, "tapado")
}

func TestRellenarDisparaEventos(t *testing.T) {
	p := abrir(t)
	ejecutar(t, p, `() => {
		window.vistos = [];
		for (const tipo of ['input', 'change'])
			document.addEventListener(tipo, e => window.vistos.push(tipo + ':' + e.target.id));
	}`)
	lista := ver(t, p)
	if e := texto(t, p, `r => window.__lw.rellenar(r, '', 'taza').error`, refDe(t, lista, "Buscar producto")); e != "" {
		t.Fatalf("rellenar: %s", e)
	}
	if e := texto(t, p, `() => window.__lw.rellenar('', 'nota para el vendedor', 'sin azúcar').error`); e != "" {
		t.Fatalf("rellenar contenteditable: %s", e)
	}
	if e := texto(t, p, `() => window.__lw.elegir('', 'Talla', 'mediana').error`); e != "" {
		t.Fatalf("elegir: %s", e)
	}
	contiene(t, texto(t, p, `() => window.vistos.join(' ')`), "input:q", "change:q", "input:nota", "input:talla", "change:talla")
	if v := texto(t, p, `() => [q.value, nota.textContent, talla.value].join('|')`); v != "taza|sin azúcar|m" {
		t.Errorf("valores = %q", v)
	}
	contiene(t, texto(t, p, `() => window.__lw.elegir('', 'Talla', 'enorme').error`), "Pequeña", "Mediana")
	contiene(t, texto(t, p, `() => window.__lw.rellenar('', 'Ir a pagar', 'x').error`), "no encontré")
}

func TestContrasenaNuncaSale(t *testing.T) {
	p := abrir(t)
	antes := texto(t, p, `() => JSON.stringify(window.__lw.foto())`)
	lista := ver(t, p)
	ref := refDe(t, lista, "Clave")
	if e := texto(t, p, `r => window.__lw.rellenar(r, '', 'secreto-nuevo').error`, ref); e != "" {
		t.Fatalf("rellenar: %s", e)
	}
	ejecutar(t, p, `() => clave.setAttribute('value', 'secreto-atributo')`)
	salidas := []string{antes, ver(t, p),
		texto(t, p, `r => JSON.stringify(window.__lw.localizar(r, ''))`, ref),
		texto(t, p, `() => JSON.stringify(window.__lw.foto())`),
		texto(t, p, `a => window.__lw.cambios(JSON.parse(a))`, antes),
		texto(t, p, `() => window.__lw.buscar('secreto')`),
		texto(t, p, `() => window.__lw.html()`),
	}
	// Un botón «mostrar contraseña» cambia el tipo: sigue siendo secreta.
	ejecutar(t, p, `() => { clave.type = 'text' }`)
	salidas = append(salidas, ver(t, p), texto(t, p, `() => window.__lw.html()`))
	for _, s := range salidas {
		noContiene(t, s, "secreto-")
	}
	if v := texto(t, p, `() => clave.getAttribute('value')`); v != "secreto-atributo" {
		t.Errorf("html() no debe tocar la página real: value = %q", v)
	}
}

func TestBuscarYHTML(t *testing.T) {
	p := abrir(t)
	contiene(t, texto(t, p, `() => window.__lw.buscar('TAZA')`), "Taza azul", "Taza roja")
	contiene(t, texto(t, p, `() => window.__lw.buscar('vacio')`), "Carrito vacío")
	contiene(t, texto(t, p, `() => window.__lw.buscar('bicicleta')`), "sin coincidencias")
	contiene(t, texto(t, p, `() => window.__lw.html()`), "<body", "Tienda de prueba")

	ejecutar(t, p, `() => { document.body.innerText = Array(30).fill('x'.repeat(900) + ' aguja ' + 'y'.repeat(900)).join('\n') }`)
	s := texto(t, p, `() => window.__lw.buscar('aguja')`)
	if n := len(strings.Split(s, "\n")); n != 11 {
		t.Errorf("líneas = %d, quería 10 más el aviso", n)
	}
	if len(s) > 2500 {
		t.Errorf("buscar devolvió %d bytes", len(s))
	}
}

func TestCambiosSoloLoNuevo(t *testing.T) {
	p := abrir(t)
	ejecutar(t, p, `() => { window.antes = window.__lw.foto() }`)
	contiene(t, texto(t, p, `() => window.__lw.cambios(window.antes)`), "sin cambios")

	ejecutar(t, p, `() => { document.getElementById('estado').textContent = '1 producto en el carrito' }`)
	s := texto(t, p, `() => window.__lw.cambios(window.antes)`)
	contiene(t, s, "+ 1 producto en el carrito", "- Carrito vacío")
	noContiene(t, s, "Taza", "Tienda de prueba")
}

func TestDetectaCaptcha(t *testing.T) {
	p := abrir(t)
	hay := func() bool {
		return ejecutar(t, p, `() => window.__lw.captcha()`).Value.Bool()
	}
	poner := func(src, estilo string) {
		ejecutar(t, p, `(src, estilo) => {
			document.querySelectorAll('iframe').forEach(f => f.remove());
			const f = document.createElement('iframe');
			f.src = src; f.style.cssText = 'width:300px;height:80px;' + estilo;
			document.body.prepend(f);
		}`, src, estilo)
	}
	if hay() {
		t.Fatal("la tienda no tiene captcha")
	}
	for _, src := range []string{
		"https://www.google.com/recaptcha/api2/anchor?k=1",
		"https://newassets.hcaptcha.com/captcha/v1/x",
		"https://challenges.cloudflare.com/cdn-cgi/challenge-platform/x",
	} {
		poner(src, "")
		if !hay() {
			t.Errorf("no detectó %s", src)
		}
	}
	poner("https://www.google.com/recaptcha/api2/anchor?k=1", "display:none")
	if hay() {
		t.Error("un iframe oculto no cuenta")
	}
	poner("https://www.google.com/recaptcha/api2/anchor?k=1&size=invisible", "")
	if hay() {
		t.Error("la insignia del reCAPTCHA invisible no cuenta")
	}
	poner("https://ejemplo.invalid/?u=hcaptcha.com", "")
	if hay() {
		t.Error("solo cuenta el dominio del proveedor")
	}
	// Ya resuelto por la persona: la casilla sigue visible, pero no estorba.
	poner("https://www.google.com/recaptcha/api2/anchor?k=1", "")
	ejecutar(t, p, `() => {
		const a = document.createElement('textarea');
		a.name = 'g-recaptcha-response'; a.style.display = 'none'; a.value = 'token';
		document.body.append(a);
	}`)
	if hay() {
		t.Error("un captcha resuelto no cuenta")
	}
}

// poner reemplaza el contenido de la página de prueba.
func poner(t *testing.T, p *rod.Page, cuerpo string) {
	t.Helper()
	ejecutar(t, p, `h => { document.body.innerHTML = h }`, cuerpo)
}

// sinPunto exige un error y que no se haya dado dónde hacer clic.
func sinPunto(t *testing.T, r punto, partes ...string) {
	t.Helper()
	if r.Error == "" || r.X != 0 || r.Y != 0 {
		t.Errorf("quería error y sin punto: %+v", r)
	}
	contiene(t, r.Error, partes...)
}

func TestReferenciaDeOtroDocumento(t *testing.T) {
	p := abrir(t)
	vieja := refDe(t, ver(t, p), "Ofertas")
	if err := p.Navigate(texto(t, p, `() => location.href`)); err != nil {
		t.Fatalf("recargar: %v", err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatalf("cargar: %v", err)
	}
	inyectar(t, p)
	if nueva := refDe(t, ver(t, p), "Ofertas"); nueva == vieja {
		t.Errorf("la referencia %s se repitió tras recargar", nueva)
	}
	contiene(t, localizar(t, p, vieja, "").Error, "referencia vieja, usa ver")
}

func TestExactoInutilizableNoCaeEnParcial(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<button disabled>Enviar</button><button>Enviar y borrar</button>
		<button style="display:none">Salir</button><button>Salir sin guardar</button>
		<input aria-label="Correo" disabled><input aria-label="Correo alternativo">
		<select aria-label="País" disabled><option>Perú</option></select>
		<select aria-label="País de envío"><option>Perú</option></select>`)
	sinPunto(t, localizar(t, p, "", "Enviar"), "deshabilitado")
	sinPunto(t, localizar(t, p, "", "Salir"), "oculto")
	contiene(t, texto(t, p, `() => window.__lw.rellenar('', 'Correo', 'a@b.c').error`), "deshabilitado")
	contiene(t, texto(t, p, `() => window.__lw.elegir('', 'País', 'Perú').error`), "deshabilitado")
}

func TestControlAnidadoNoSeClica(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<div role="button" aria-label="Producto" style="width:300px;height:100px;display:flex;align-items:center;justify-content:center">
			<button>Eliminar</button></div>
		<div role="button" aria-label="Fila" style="width:300px;height:100px;display:flex;align-items:center;justify-content:center">
			<label style="display:block;width:100px;height:40px">x<input type="checkbox" style="display:none"></label></div>
		<input id="c" type="checkbox" style="position:absolute;top:300px;left:10px;width:20px;height:20px">
		<label for="c" style="position:absolute;top:295px;left:0;width:200px;height:40px;text-align:center">
			<a href="#t" style="display:block;line-height:40px">Términos</a></label>
		<button style="position:absolute;top:400px;width:200px;height:60px"><span style="display:block;line-height:60px">Normal</span></button>`)
	sinPunto(t, localizar(t, p, "", "Producto"), "Eliminar")
	sinPunto(t, localizar(t, p, "", "Fila"), "otro control")
	// La casilla queda tapada por su etiqueta, y en ese punto hay un enlace.
	casilla := regexp.MustCompile(`(?m)^(` + patronRef + `) casilla «Términos»`).FindStringSubmatch(ver(t, p))
	if casilla == nil {
		t.Fatalf("no está la casilla:\n%s", ver(t, p))
	}
	sinPunto(t, localizar(t, p, casilla[1], ""), "Términos")
	if r := localizar(t, p, "", "Normal"); r.Error != "" {
		t.Errorf("un adorno dentro del botón no estorba: %+v", r)
	}
}

func TestReferenciaDeNodoReutilizado(t *testing.T) {
	p := abrir(t)
	cuerpo := `<ul><li><span id="n">Taza azul</span> <a id="a" href="/p/1">Ver</a></li></ul>`
	for nombre, cambio := range map[string]string{
		"fila":      `() => { n.textContent = 'Taza roja' }`,
		"destino":   `() => { a.setAttribute('href', '/p/2') }`,
		"dirección": `() => { history.pushState({}, '', '/otra') }`,
	} {
		poner(t, p, cuerpo)
		ref := refDe(t, ver(t, p), "Ver")
		ejecutar(t, p, cambio)
		if e := localizar(t, p, ref, "").Error; !strings.Contains(e, "referencia vieja") {
			t.Errorf("cambio de %s: error = %q", nombre, e)
		}
		// Un ver posterior no resucita la referencia con otro significado.
		if nueva := refDe(t, ver(t, p), "Ver"); nueva == ref {
			t.Errorf("cambio de %s: se reutilizó %s", nombre, ref)
		}
	}
}

func TestNombreLargoSeComparaEntero(t *testing.T) {
	p := abrir(t)
	largo := strings.Repeat("a", 130)
	poner(t, p, `<button id="b">`+largo+` uno</button><button>`+largo+` dos</button>`)
	r := localizar(t, p, "", largo+" dos")
	if r.Error != "" {
		t.Fatalf("el nombre completo debía bastar: %+v", r)
	}
	ref := localizar(t, p, "", largo+" uno").Ref
	ejecutar(t, p, `t => { b.textContent = t }`, largo+" tres")
	contiene(t, localizar(t, p, ref, "").Error, "referencia vieja")
}

func TestParcialNoActua(t *testing.T) {
	p := abrir(t)
	r := localizar(t, p, "", "pagar")
	sinPunto(t, r, "Ir a pagar", "usa ref")
	if ref := regexp.MustCompile(patronRef).FindString(r.Error); localizar(t, p, ref, "").Error != "" {
		t.Errorf("la referencia del error no sirve: %q", r.Error)
	}
	contiene(t, texto(t, p, `() => window.__lw.rellenar('', 'Buscar', 'x').error`), "usa ref")
	contiene(t, texto(t, p, `() => window.__lw.elegir('', 'Talla', 'media').error`), "Mediana", "exacto")
	if v := texto(t, p, `() => q.value + '|' + talla.value`); v != "|s" {
		t.Errorf("no debía cambiar nada: %q", v)
	}
}

func TestElegirEnMultipleReemplaza(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<select id="m" multiple aria-label="Extras"><option selected>Uno</option><option>Dos</option></select>`)
	if e := texto(t, p, `() => window.__lw.elegir('', 'Extras', 'Dos').error`); e != "" {
		t.Fatalf("elegir: %s", e)
	}
	if v := texto(t, p, `() => Array.from(m.selectedOptions, o => o.label).join(',')`); v != "Dos" {
		t.Errorf("seleccionadas = %q", v)
	}
}

func TestComprobarAntesDeClicar(t *testing.T) {
	p := abrir(t)
	r := localizar(t, p, "", "Ir a pagar")
	if r.Ref == "" || r.Error != "" {
		t.Fatalf("localizar = %+v", r)
	}
	comprobar := func() string {
		return texto(t, p, `(r, x, y) => window.__lw.comprobar(r, x, y).error`, r.Ref, r.X, r.Y)
	}
	if e := comprobar(); e != "" {
		t.Fatalf("comprobar: %s", e)
	}
	// La página se movió: en ese punto ya no está.
	ejecutar(t, p, `() => scrollBy(0, 300)`)
	if comprobar() == "" {
		t.Error("quería error tras moverse la página")
	}
	ejecutar(t, p, `() => { scrollBy(0, -300); pago.textContent = 'Borrar todo' }`)
	contiene(t, comprobar(), "referencia vieja")
}

func TestHTMLNoFiltraPlantillas(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<template><input type="password" value="secreto-plantilla"></template>
		<noscript><input type="password" value="secreto-noscript"></noscript>
		<div><template><div><input autocomplete="current-password" value="secreto-anidado"></div></template></div>`)
	noContiene(t, texto(t, p, `() => window.__lw.html()`), "secreto-")
}

func TestAutocompleteConPasswordEnMedio(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<input aria-label="Llave" autocomplete="current-password webauthn" value="secreto-llave">`)
	contiene(t, ver(t, p), "contraseña «Llave»")
	noContiene(t, texto(t, p, `() => window.__lw.html()`), "secreto-")
}

func TestEnieNoEsEne(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<button>Año</button><p>Mañana</p>`)
	contiene(t, localizar(t, p, "", "ano").Error, "no encontré")
	contiene(t, texto(t, p, `() => window.__lw.buscar('manana')`), "sin coincidencias")
	contiene(t, texto(t, p, `() => window.__lw.buscar('MAÑANA')`), "Mañana")
}

func TestRellenarExigeElFoco(t *testing.T) {
	p := abrir(t)
	ejecutar(t, p, `() => { q.addEventListener('focus', () => clave.focus()); clave.value = '' }`)
	contiene(t, texto(t, p, `() => window.__lw.rellenar('', 'Buscar producto', 'taza').error`), "foco")
	if v := texto(t, p, `() => q.value + '|' + clave.value`); v != "|" {
		t.Errorf("no debía escribir en ningún lado: %q", v)
	}
}

type destino struct {
	Ref, Descripcion, Riesgo, Error string
}

func consultar(t *testing.T, p *rod.Page, js string, args ...any) destino {
	t.Helper()
	var d destino
	if err := ejecutar(t, p, js, args...).Value.Unmarshal(&d); err != nil {
		t.Fatalf("%s: %v", js, err)
	}
	return d
}

func TestApuntarResuelveSinTocarLaPagina(t *testing.T) {
	p := abrir(t)
	ejecutar(t, p, `() => {
		window.eventos = [];
		for (const t of ['focusin', 'input', 'change', 'scroll']) addEventListener(t, () => eventos.push(t), true);
	}`)
	const js = `(a, r, s) => window.__lw.apuntar(a, r, s)`
	campo := consultar(t, p, js, "escribir", "", "Buscar producto")
	lista := consultar(t, p, js, "elegir", "", "Talla")
	contiene(t, campo.Descripcion, "campo «Buscar producto»")
	contiene(t, lista.Descripcion, "lista «Talla»")
	if campo.Ref == "" || campo.Error != "" || lista.Ref == "" || lista.Error != "" {
		t.Fatalf("sin ref o con error: %+v %+v", campo, lista)
	}
	// La misma ref vuelve a resolver, y una que no sirve para la acción no.
	if otra := consultar(t, p, js, "escribir", campo.Ref, ""); otra.Ref != campo.Ref {
		t.Errorf("la ref cambió: %+v", otra)
	}
	contiene(t, consultar(t, p, js, "elegir", campo.Ref, "").Error, "no admite")
	if e := texto(t, p, `() => eventos.join()+'|'+scrollY+'|'+document.activeElement.tagName`); e != "|0|BODY" {
		t.Errorf("apuntar tocó la página: %s", e)
	}
}

func TestFocoDescribeElElementoEnfocado(t *testing.T) {
	p := abrir(t)
	const js = `() => window.__lw.foco()`
	nada := consultar(t, p, js)
	contiene(t, nada.Descripcion, "ningún elemento")
	if nada.Ref == "" || nada.Error != "" {
		t.Fatalf("sin foco: %+v", nada)
	}
	ejecutar(t, p, `() => document.getElementById('pago').focus()`)
	pago := consultar(t, p, js)
	contiene(t, pago.Descripcion, "botón «Ir a pagar»")
	if pago.Ref == nada.Ref || consultar(t, p, js).Ref != pago.Ref {
		t.Errorf("la ref del foco no es estable: %+v %+v", nada, pago)
	}
	// El mismo nodo reutilizado para otra cosa deja de ser «el mismo».
	ejecutar(t, p, `() => { document.getElementById('pago').textContent = 'Borrar cuenta'; }`)
	if consultar(t, p, js).Ref == pago.Ref {
		t.Error("cambió el botón enfocado y la ref siguió igual")
	}
	ejecutar(t, p, `() => {
		const h = document.createElement('div'); document.body.append(h);
		const b = document.createElement('button'); b.textContent = 'En la sombra';
		h.attachShadow({ mode: 'open' }).append(b); b.focus();
	}`)
	contiene(t, consultar(t, p, js).Descripcion, "En la sombra")
	ejecutar(t, p, `() => {
		const m = document.createElement('iframe'); document.body.append(m); m.focus();
	}`)
	contiene(t, consultar(t, p, js).Error, "marco")
}

func TestCajaYTapar(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<button>Ir</button><input type="password" id="c" value="x">`)
	ref := localizar(t, p, "", "Ir").Ref
	var c struct {
		Width, Height float64
		Error         string
	}
	if err := ejecutar(t, p, `r => window.__lw.caja(r)`, ref).Value.Unmarshal(&c); err != nil {
		t.Fatal(err)
	}
	if c.Error != "" || c.Width <= 0 || c.Height <= 0 {
		t.Errorf("caja = %+v", c)
	}
	// Una contraseña mostrada como texto no debe salir en la foto.
	ver := `() => { const i = document.getElementById('c'); i.type = 'text'; return getComputedStyle(i).webkitTextSecurity }`
	ejecutar(t, p, `() => window.__lw.ver()`)
	ejecutar(t, p, `() => window.__lw.tapar()`)
	if v := ejecutar(t, p, ver).Value.Str(); v != "disc" {
		t.Errorf("sin tapar: %q", v)
	}
	ejecutar(t, p, `() => window.__lw.destapar()`)
	if v := ejecutar(t, p, ver).Value.Str(); v != "none" {
		t.Errorf("quedó tapado: %q", v)
	}
}

func TestApuntarArchivo(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<form method="post" action="https://otro.test/s"><label>CV <input type="file"></label></form><button>Ir</button>`)
	j := juzgar(t, p, `() => window.__lw.apuntar('subir', '', 'CV')`)
	if !strings.Contains(j.Riesgo, "sube un archivo") || j.Destino != "otro.test" {
		t.Errorf("juicio = %+v", j)
	}
	if v := ejecutar(t, p, `r => window.__lw.nodo(r).type`, j.Ref).Value.Str(); v != "file" {
		t.Errorf("nodo = %q", v)
	}
	var otro juicio
	if err := ejecutar(t, p, `() => window.__lw.apuntar('subir', '', 'Ir')`).Value.Unmarshal(&otro); err != nil {
		t.Fatal(err)
	}
	if otro.Error == "" {
		t.Errorf("un botón no recibe archivos: %+v", otro)
	}
}

func TestTaparAlcanzaShadowDOMYMarcos(t *testing.T) {
	p := abrir(t)
	poner(t, p, `<div id="h"></div><iframe srcdoc="<input type=password>"></iframe>`)
	ejecutar(t, p, `() => { document.getElementById('h').attachShadow({mode: 'open'}).innerHTML = '<input type="text" autocomplete="current-password">' }`)
	ejecutar(t, p, `() => window.__lw.tapar()`)
	if v := ejecutar(t, p, `() => getComputedStyle(document.getElementById('h').shadowRoot.querySelector('input')).webkitTextSecurity`).Value.Str(); v != "disc" {
		t.Errorf("shadow: %q", v)
	}
	if v := ejecutar(t, p, `() => getComputedStyle(document.querySelector('iframe')).visibility`).Value.Str(); v != "hidden" {
		t.Errorf("marco: %q", v)
	}
	ejecutar(t, p, `() => window.__lw.destapar()`)
	if v := ejecutar(t, p, `() => getComputedStyle(document.querySelector('iframe')).visibility`).Value.Str(); v != "visible" {
		t.Errorf("quedó oculto: %q", v)
	}
}
