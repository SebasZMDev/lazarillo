package paginajs

import (
	"testing"

	"github.com/go-rod/rod"
)

type juicio struct {
	Ref, Riesgo, Destino, Envio, Error string
}

// riesgoClic monta el cuerpo y dice qué se juzgaría al hacer clic en «nombre».
func riesgoClic(t *testing.T, p *rod.Page, cuerpo, nombre string) juicio {
	t.Helper()
	poner(t, p, cuerpo)
	j := juzgar(t, p, `s => window.__lw.localizar('', s)`, nombre)
	// comprobar, justo antes del clic, tiene que ver lo mismo.
	r := localizar(t, p, "", nombre)
	otra := juzgar(t, p, `(r, x, y) => window.__lw.comprobar(r, x, y)`, r.Ref, r.X, r.Y)
	if otra.Riesgo != j.Riesgo || otra.Destino != j.Destino || otra.Envio != j.Envio {
		t.Errorf("comprobar difiere de localizar: %+v %+v", otra, j)
	}
	return j
}

// riesgoTecla enfoca #f y dice qué se juzgaría al pulsar la tecla.
func riesgoTecla(t *testing.T, p *rod.Page, cuerpo, tecla string) juicio {
	t.Helper()
	poner(t, p, cuerpo)
	ejecutar(t, p, `() => document.getElementById('f')?.focus()`)
	return juzgar(t, p, `k => window.__lw.foco(k)`, tecla)
}

func juzgar(t *testing.T, p *rod.Page, js string, args ...any) juicio {
	t.Helper()
	var j juicio
	if err := ejecutar(t, p, js, args...).Value.Unmarshal(&j); err != nil {
		t.Fatalf("%s: %v", js, err)
	}
	if j.Error != "" {
		t.Fatalf("%s: %s", js, j.Error)
	}
	return j
}

func exigir(t *testing.T, caso string, j juicio, riesgoso bool) {
	t.Helper()
	if (j.Riesgo != "") != riesgoso {
		t.Errorf("%s: riesgo = %q, quería riesgoso=%v", caso, j.Riesgo, riesgoso)
	}
}

func TestRiesgoPorTexto(t *testing.T) {
	p := abrir(t)
	for _, n := range []string{"Pagar", "Comprar ya", "Confirmar", "Enviar", "Publicar", "Eliminar", "BORRAR",
		"Cancelar suscripción", "Transferir", "Pay now", "Buy", "Place order", "Send", "Submit", "Delete", "Remove"} {
		exigir(t, n, riesgoClic(t, p, `<button type="button">`+n+`</button>`, n), true)
	}
	for _, n := range []string{"Ver detalles", "Cancelar", "Ordenar por precio", "Agregar"} {
		exigir(t, n, riesgoClic(t, p, `<button type="button">`+n+`</button>`, n), false)
	}
	// El texto delata aunque otro atributo diga otra cosa, o lleve caracteres invisibles.
	exigir(t, "aria-label", riesgoClic(t, p, `<button aria-label="Ver">Pagar</button>`, "Ver"), true)
	exigir(t, "title", riesgoClic(t, p, `<button title="Delete item">x</button>`, "x"), true)
	exigir(t, "invisible", riesgoClic(t, p, "<button aria-label=\"ok\">Pa­gar</button>", "ok"), true)
	exigir(t, "enlace", riesgoClic(t, p, `<a href="/x">Eliminar cuenta</a>`, "Eliminar cuenta"), true)
	exigir(t, "manejador", riesgoClic(t, p, `<button onclick="document.forms[0].submit()">Seguir</button>`, "Seguir"), true)
	// Hacer clic en un campo no actúa.
	exigir(t, "campo", riesgoClic(t, p, `<input aria-label="Correo para enviar la factura">`, "Correo para enviar la factura"), false)
}

func TestRiesgoPorEnvioPOST(t *testing.T) {
	p := abrir(t)
	j := riesgoClic(t, p, `<form method="post" action="/alta"><button>Seguir</button></form>`, "Seguir")
	exigir(t, "post", j, true)
	contiene(t, j.Riesgo, "POST")
	contiene(t, j.Envio, "POST http://127.0.0.1", "/alta")
	if j.Destino != "" {
		t.Errorf("mismo sitio: destino = %q", j.Destino)
	}
	for caso, cuerpo := range map[string]string{
		"input":      `<form method="POST"><input type="submit" value="Seguir"></form>`,
		"imagen":     `<form method="post"><input type="image" alt="Seguir" style="width:40px;height:20px"></form>`,
		"formmethod": `<form><button formmethod="post">Seguir</button></form>`,
		"form=id":    `<form id="x" method="post"></form><button form="x">Seguir</button>`,
		"engañoso":   `<form method="post"><input name="method" type="hidden" value="get"><input name="getAttribute" type="hidden"><button>Seguir</button></form>`,
		"falso":      `<form method="post"><div role="button" tabindex="0">Seguir</div></form>`,
		"tipo botón": `<form method="post"><button type="button">Seguir</button></form>`,
		"casilla":    `<form method="post"><label><input type="checkbox" onchange="this.form.requestSubmit()">Seguir</label></form>`,
	} {
		exigir(t, caso, riesgoClic(t, p, cuerpo, "Seguir"), true)
	}
	// A otro sitio se pregunta aunque sea GET.
	j = riesgoClic(t, p, `<form action="https://otro.invalid/x"><button>Seguir</button></form>`, "Seguir")
	exigir(t, "otro sitio", j, true)
	if j.Destino != "otro.invalid" {
		t.Errorf("destino = %q", j.Destino)
	}
	if j = riesgoClic(t, p, `<form method="post"><button formaction="https://otro.invalid/x">Seguir</button></form>`, "Seguir"); j.Destino != "otro.invalid" {
		t.Errorf("formaction: destino = %q", j.Destino)
	}
	if j = riesgoClic(t, p, `<a href="https://otro.invalid/x">Delete</a>`, "Delete"); j.Destino != "otro.invalid" {
		t.Errorf("enlace: destino = %q", j.Destino)
	}
	exigir(t, "enlace en form post", riesgoClic(t, p, `<form method="post"><a href="/ayuda">Ayuda</a></form>`, "Ayuda"), false)
}

func TestRiesgoAlElegirYEscribir(t *testing.T) {
	p := abrir(t)
	apuntar := func(cuerpo, accion, valor string) juicio {
		t.Helper()
		poner(t, p, cuerpo)
		return juzgar(t, p, `(a, v) => window.__lw.apuntar(a, '', 'Dato', v)`, accion, valor)
	}
	const lista = `<select aria-label="Dato"><option>Uno</option><option>Eliminar todo</option></select>`
	exigir(t, "opción inocua", apuntar(lista, "elegir", "Uno"), false)
	exigir(t, "opción delicada", apuntar(lista, "elegir", "eliminar todo"), true)
	exigir(t, "lista en POST", apuntar(`<form method="post">`+lista+`</form>`, "elegir", "Uno"), true)
	exigir(t, "lista en GET", apuntar(`<form>`+lista+`</form>`, "elegir", "Uno"), false)
	exigir(t, "campo en POST", apuntar(`<form method="post"><input aria-label="Dato"></form>`, "escribir", "x"), false)
	exigir(t, "autoguardado", apuntar(`<form method="post"><input aria-label="Dato" onchange="guardar()"></form>`, "escribir", "x"), true)
	exigir(t, "manejador", apuntar(`<input aria-label="Dato" onblur="this.form.submit()">`, "escribir", "x"), true)
}

func TestBuscadorGETNoEsRiesgo(t *testing.T) {
	p := abrir(t)
	const f = `<form action="/buscar"><input id="f" type="search" aria-label="Producto"><button>Buscar</button></form>`
	exigir(t, "clic", riesgoClic(t, p, f, "Buscar"), false)
	exigir(t, "enter", riesgoTecla(t, p, f, "Enter"), false)
	exigir(t, "sin formulario", riesgoTecla(t, p, `<input id="f" type="search">`, "Enter"), false)
	exigir(t, "texto en GET", riesgoTecla(t, p, `<form><input id="f"></form>`, "Enter"), false)
}

func TestEnterEnFormularioPOSTEsRiesgo(t *testing.T) {
	p := abrir(t)
	for caso, cuerpo := range map[string]string{
		"campo":           `<form method="post"><input id="f"><button>Seguir</button></form>`,
		"sin botón":       `<form method="post"><input id="f"></form>`,
		"botón":           `<form method="post"><button id="f">Seguir</button></form>`,
		"formmethod":      `<form><input id="f"><button formmethod="post">Seguir</button></form>`,
		"botón delicado":  `<form><input id="f"><button>Pagar</button></form>`,
		"otro sitio":      `<form action="https://otro.invalid/"><input id="f"></form>`,
		"mensaje":         `<textarea id="f"></textarea>`,
		"editor":          `<div id="f" contenteditable="true">hola</div>`,
		"suelto":          `<input id="f">`,
		"nada enfocado":   `<p>hola</p>`,
		"botón sin texto": `<div id="f" tabindex="0" role="button">Eliminar</div>`,
	} {
		exigir(t, caso, riesgoTecla(t, p, cuerpo, "Enter"), true)
	}
	const pagar = `<button id="f">Pagar</button>`
	exigir(t, "espacio", riesgoTecla(t, p, pagar, " "), true)
	exigir(t, "tab", riesgoTecla(t, p, pagar, "Tab"), false)
	exigir(t, "espacio al escribir", riesgoTecla(t, p, `<textarea id="f"></textarea>`, " "), false)
	exigir(t, "suprimir fuera de un campo", riesgoTecla(t, p, `<div id="f" tabindex="0">fila</div>`, "Delete"), true)
	exigir(t, "retroceso en un campo", riesgoTecla(t, p, `<input id="f">`, "Backspace"), false)
	exigir(t, "flecha en lista POST", riesgoTecla(t, p, `<form method="post"><select id="f"><option>a</option></select></form>`, "ArrowDown"), true)
}

// «Comprar» a secas mete al carrito (Buscalibre): no se pregunta. En el carrito
// o el pago, o si envía un formulario POST, sí.
func TestRiesgoComprarAlCarrito(t *testing.T) {
	p := abrir(t)
	const boton = `<button type="button">Comprar</button>`
	exigir(t, "producto", riesgoClic(t, p, boton, "Comprar"), false)
	exigir(t, "form post", riesgoClic(t, p, `<form method="post"><button>Comprar</button></form>`, "Comprar"), true)
	exigir(t, "comprar ahora", riesgoClic(t, p, `<button type="button">Comprar ahora</button>`, "Comprar ahora"), true)
	for _, ruta := range []string{"/v2/carro", "/checkout", "/pago"} {
		poner(t, p, boton)
		ejecutar(t, p, `() => history.pushState({}, '', '`+ruta+`')`)
		exigir(t, ruta, juzgar(t, p, `s => window.__lw.localizar('', s)`, "Comprar"), true)
	}
}

func TestRiesgoConPronombres(t *testing.T) {
	p := abrir(t)
	for _, n := range []string{"Envíanos tu pedido", "Envíanoslo", "Cómpramelo", "Bórratelo"} {
		exigir(t, n, riesgoClic(t, p, `<button type="button">`+n+`</button>`, n), true)
	}
}

// Un formulario GET sin action suele manejarlo el código de la página: la
// ventana no debe presentar la URL actual como la petición que saldrá.
func TestEnvioGETSinDestinoNoSeInventa(t *testing.T) {
	p := abrir(t)
	j := riesgoClic(t, p, `<form><button>Enviar</button></form>`, "Enviar")
	if j.Envio != "no se sabe qué petición saldrá" {
		t.Errorf("envio = %q", j.Envio)
	}
}
