package paginajs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-rod/rod/lib/proto"
)

// I1: todo motivo que venga de un formulario lleva su destino.
func TestDestinoEnTodosLosCaminosDeFormulario(t *testing.T) {
	p := abrir(t)
	const otro = `<form method="post" action="https://otro.invalid/x">`
	destino := func(caso string, j juicio) {
		t.Helper()
		if j.Riesgo == "" || j.Destino != "otro.invalid" {
			t.Errorf("%s: %+v", caso, j)
		}
		noContiene(t, j.Riesgo, "otro.invalid") // el host lo elige la página
	}
	for caso, cuerpo := range map[string]string{
		"type=button": otro + `<button type="button">Seguir</button></form>`,
		"role=button": otro + `<div role="button">Seguir</div></form>`,
		"onclick":     otro + `<div onclick="x()">Seguir</div></form>`,
		"casilla":     otro + `<label><input type="checkbox" onchange="x()">Seguir</label></form>`,
		"opción":      otro + `<label><input type="radio" onchange="x()">Seguir</label></form>`,
		"formaction":  `<form method="post"><button type="button">Seguir</button><button formaction="https://otro.invalid/y">B</button></form>`,
		"manejador":   `<form action="https://otro.invalid/x"></form><button onclick="document.forms[0].submit()">Seguir</button>`,
		"envío":       otro + `<button>Seguir</button></form>`,
	} {
		destino(caso, riesgoClic(t, p, cuerpo, "Seguir"))
	}
	for accion, cuerpo := range map[string]string{
		"elegir":   otro + `<select aria-label="Dato"><option>Uno</option></select></form>`,
		"escribir": otro + `<input aria-label="Dato" onchange="x()"></form>`,
	} {
		poner(t, p, cuerpo)
		destino(accion, juzgar(t, p, `a => window.__lw.apuntar(a, '', 'Dato', 'Uno')`, accion))
	}
	// El motivo puede venir solo del texto de la opción.
	poner(t, p, `<form action="https://otro.invalid/x"><select aria-label="Dato"><option>Eliminar</option></select></form>`)
	destino("opción delicada", juzgar(t, p, `() => window.__lw.apuntar('elegir', '', 'Dato', 'Eliminar')`))
	destino("flecha", riesgoTecla(t, p, otro+`<select id="f"><option>a</option></select></form>`, "ArrowDown"))
}

// I2: formas verbales, como palabra entera.
func TestPalabrasEnteras(t *testing.T) {
	p := abrir(t)
	con := func(n string) juicio {
		return riesgoClic(t, p, `<button type="button" aria-label="x">`+n+`</button>`, "x")
	}
	for _, n := range []string{"Paga ahora", "Pague aquí", "Compra", "Elimina esto", "Envía", "ENVIAR", "Borra", "Confirma",
		"Publica", "Transfiere", "Cancelar la suscripción", "Cancelar suscripción", "Delete.", "(pay)",
		"Eliminarlo", "Borrarla", "Comprarlo", "Enviarlo", "Pagarlo", "Cómpralo", "Elimínalo", "Págalo",
		"Borrarlos", "Eliminarlas", "Enviarle", "Pagarles", "Envíame", "Publicarse",
		"Pa️gar", "Pa͏gar", "Pa​gar"} {
		exigir(t, n, con(n), true)
	}
	for _, n := range []string{"Paypal", "Compras", "Border", "Envíos", "Pagaré", "Sender", "Compraña", "Cancelar", "Mi suscripción"} {
		exigir(t, n, con(n), false)
	}
}

func TestPalabrasDeCompraYPublicacion(t *testing.T) {
	p := abrir(t)
	con := func(n string) juicio {
		return riesgoClic(t, p, `<button type="button" aria-label="x">`+n+`</button>`, "x")
	}
	for _, n := range []string{"Realizar pedido", "Finalizar pedido", "Complete purchase", "Confirm", "Checkout",
		"Check out", "Check-out", "Publish", "Transfer funds"} {
		exigir(t, n, con(n), true)
	}
	for _, n := range []string{"Mis pedidos", "Purchased", "Confirmation", "Checkbox", "Check outlet", "Publisher", "Transferred"} {
		exigir(t, n, con(n), false)
	}
}

// I3: dentro de un editor también hay botones.
func TestBotonesDentroDeUnEditor(t *testing.T) {
	p := abrir(t)
	const editor = `<div contenteditable="true" aria-label="Editor">texto `
	exigir(t, "botón", riesgoClic(t, p, editor+`<button contenteditable="false">Eliminar</button></div>`, "Eliminar"), true)
	exigir(t, "botón editable", riesgoClic(t, p, editor+`<button>Eliminar</button></div>`, "Eliminar"), true)
	exigir(t, "enlace", riesgoClic(t, p, editor+`<a href="/x">Pagar</a></div>`, "Pagar"), true)
	exigir(t, "espacio", riesgoTecla(t, p, editor+`<button id="f">Pagar</button></div>`, " "), true)
	exigir(t, "el editor", riesgoClic(t, p, `<div contenteditable="true" aria-label="Editor">pagar mañana</div>`, "Editor"), false)
}

// I4: lo que la persona ve no puede esconderse tras aria-label.
func TestTextoVisibleDistintoDelNombre(t *testing.T) {
	p := abrir(t)
	type ve struct{ Visible, Riesgo, Error string }
	mirar := func(cuerpo, nombre string) ve {
		t.Helper()
		poner(t, p, cuerpo)
		var v ve
		if err := ejecutar(t, p, `n => window.__lw.localizar('', n)`, nombre).Value.Unmarshal(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := mirar(`<button aria-label="Ver">Pagar 500</button>`, "Ver"); v.Visible != "Pagar 500" || v.Riesgo == "" {
		t.Errorf("botón: %+v", v)
	}
	if v := mirar(`<input type="button" aria-label="Ver" value="Borrar todo">`, "Ver"); v.Visible != "Borrar todo" || v.Riesgo == "" {
		t.Errorf("input: %+v", v)
	}
	if v := mirar(`<label for="c">Borrar historial</label><input id="c" type="checkbox" aria-label="Ver">`, "Ver"); v.Visible != "Borrar historial" || v.Riesgo == "" {
		t.Errorf("casilla: %+v", v)
	}
	if v := mirar(`<button>Seguir</button>`, "Seguir"); v.Visible != "" {
		t.Errorf("igual al nombre: %+v", v)
	}
	// Cambiar solo lo visible invalida lo aprobado.
	poner(t, p, `<button id="b" aria-label="Ver">Ver 5</button>`)
	r := localizar(t, p, "", "Ver")
	ejecutar(t, p, `() => { b.textContent = 'Ver 5000' }`)
	contiene(t, texto(t, p, `(r, x, y) => window.__lw.comprobar(r, x, y).error`, r.Ref, r.X, r.Y), "referencia vieja")
}

func TestEnvioSinRecortar(t *testing.T) {
	p := abrir(t)
	largo := strings.Repeat("a", 400)
	j := riesgoClic(t, p, `<form method="post" action="/`+largo+`fin"><button>Seguir</button></form>`, "Seguir")
	contiene(t, j.Envio, largo+"fin")
}

// El host que elige la página va en el recuadro ajeno, no entre lo propio.
func TestVentanaDeConfirmacion(t *testing.T) {
	abrir(t) // asegura el navegador
	srv := httptest.NewServer(http.FileServer(http.Dir("../../extension")))
	t.Cleanup(srv.Close)
	p, err := navegador.Page(proto.TargetCreateTarget{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if _, err := p.EvalOnNewDocument(`window.chrome = { runtime: { sendMessage: async () => ({
		tipo: 'peticion', riesgo: 'motivo propio', url: 'https://a.test/', destino: 'host-ajeno.test',
		visible: '<b>Pagar</b>', descripcion: 'botón «Ver»' }) } }`); err != nil {
		t.Fatal(err)
	}
	if err := p.Navigate(srv.URL + "/confirmar.html?id=1"); err != nil {
		t.Fatal(err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatal(err)
	}
	contiene(t, texto(t, p, `() => document.querySelector('#destino.ajeno')?.textContent || ''`), "host-ajeno.test")
	contiene(t, texto(t, p, `() => document.querySelector('#visible.ajeno')?.textContent || ''`), "<b>Pagar</b>")
	contiene(t, texto(t, p, `() => document.body.innerText`), "bloqueada")
}
