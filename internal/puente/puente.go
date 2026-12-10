package puente

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	esperaClave     = 10 * time.Second // para mandar la clave tras conectar
	esperaEnvio     = 10 * time.Second // para escribir un mensaje en el WebSocket
	maximoPedido    = 1 << 20          // 1 MiB (1 << 20 es 2 elevado a 20)
	maximoRespuesta = 32 << 20         // 32 MiB: la respuesta puede traer HTML
)

const (
	errSinExtension = "extensión no conectada: abre Chrome, revisa que la extensión Lazarillo esté activa y que tenga la clave"
	errDesconexion  = "la extensión se desconectó a mitad del pedido; no se reintentó y algunos pasos pueden haberse hecho: revisa la pestaña antes de repetir"
	errTiempo       = "tiempo agotado esperando a la extensión; algunos pasos pueden haberse hecho: revisa la pestaña antes de repetir"
)

// Puente reenvía pedidos a la única extensión conectada. No guarda nada en disco.
type Puente struct {
	clave  string
	limite time.Duration // tiempo máximo por pedido
	latido time.Duration // cada cuánto se manda el ping
	espera time.Duration // cuánto se aguarda a que se conecte la extensión

	// Cada petición HTTP corre en su propia goroutine; el Mutex deja que solo
	// una a la vez toque los campos de abajo.
	mu     sync.Mutex
	ext    *extension // nil si no hay ninguna
	ultimo int        // último ID interno repartido
	// Se cierra (y se cambia por otro) cada vez que se conecta una extensión.
	llegada chan struct{}
}

// extension es una conexión WebSocket ya autenticada.
type extension struct {
	conn *websocket.Conn
	// Pedidos en vuelo, indexados por ID interno. Protegido por Puente.mu.
	pendientes map[string]*pendiente
	// Se cierra al perder la conexión: un canal cerrado «avisa» a todos los
	// que estén esperando en él.
	cerrada chan struct{}
}

// pendiente es un pedido que aún espera su respuesta final.
type pendiente struct {
	// Un canal (chan) pasa valores entre goroutines.
	final  chan Respuesta
	avance Respuesta // último parcial recibido (vacío si no llegó ninguno)
}

// Nuevo crea un puente que exige esa clave de emparejamiento.
func Nuevo(clave string) *Puente {
	// espera: un puente recién arrancado aún no tiene extensión, y ella tarda
	// hasta 30 s en reintentar la conexión.
	return &Puente{clave: clave, limite: 90 * time.Second, latido: 20 * time.Second,
		espera: 35 * time.Second, llegada: make(chan struct{})}
}

// Handler devuelve las rutas del puente. Quien lo sirva debe escuchar solo en
// 127.0.0.1.
func (p *Puente) Handler() http.Handler {
	// ServeMux reparte cada petición según "MÉTODO /ruta".
	m := http.NewServeMux()
	m.HandleFunc("GET /ext", p.atenderExtension)
	m.HandleFunc("POST /cmd", p.atenderPedido)
	m.HandleFunc("GET /salud", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, saludo)
	})
	return m
}

// claveValida compara en tiempo constante, para que no se pueda adivinar la
// clave midiendo cuánto tarda el rechazo. Un puente sin clave rechaza todo.
func (p *Puente) claveValida(c string) bool {
	return p.clave != "" && subtle.ConstantTimeCompare([]byte(c), []byte(p.clave)) == 1
}

func (p *Puente) actual() *extension {
	p.mu.Lock()
	// defer ejecuta la línea al salir de la función, pase lo que pase.
	defer p.mu.Unlock()
	return p.ext
}

func (p *Puente) atenderExtension(w http.ResponseWriter, r *http.Request) {
	// Una página web no puede falsificar Origin: así queda fuera.
	if !strings.HasPrefix(r.Header.Get("Origin"), "chrome-extension://") {
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	}
	// InsecureSkipVerify solo apaga la comprobación de origen de la librería
	// (exige mismo host); el origen ya se comprobó arriba.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		log.Printf("puente: no se pudo abrir el WebSocket: %v", err)
		return
	}
	defer conn.CloseNow()

	// Un context con límite cancela la operación si se pasa del tiempo.
	ctx, cancelar := context.WithTimeout(r.Context(), esperaClave)
	var saludo struct {
		Clave string `json:"clave"`
	}
	err = wsjson.Read(ctx, conn, &saludo)
	cancelar()
	if err != nil || !p.claveValida(saludo.Clave) {
		conn.Close(websocket.StatusPolicyViolation, "clave incorrecta")
		return
	}
	conn.SetReadLimit(maximoRespuesta)

	e := &extension{conn: conn, pendientes: map[string]*pendiente{}, cerrada: make(chan struct{})}
	// Va antes de registrarla, así llega antes que cualquier pedido: con esto la
	// extensión sabe que la clave valió.
	if err := e.enviar(map[string]string{"tipo": "aceptada"}); err != nil {
		return
	}
	p.mu.Lock()
	vieja := p.ext
	p.ext = e
	close(p.llegada) // despierta a los pedidos que esperaban
	p.llegada = make(chan struct{})
	p.mu.Unlock()
	if vieja != nil {
		// «go» lanza la función en otra goroutine: Close espera la despedida
		// del otro lado y no queremos frenar a la nueva.
		go vieja.conn.Close(websocket.StatusNormalClosure, "reemplazada por otra conexión")
	}
	log.Print("puente: extensión conectada")

	defer func() {
		p.mu.Lock()
		if p.ext == e { // puede que ya la haya reemplazado otra
			p.ext = nil
		}
		p.mu.Unlock()
		close(e.cerrada)
		log.Print("puente: extensión desconectada")
	}()
	go p.latir(e)
	p.leer(e)
}

// leer entrega cada respuesta final a quien la espera y anota los parciales,
// hasta que se corte la conexión.
func (p *Puente) leer(e *extension) {
	for {
		var r Respuesta
		if err := wsjson.Read(context.Background(), e.conn, &r); err != nil {
			return
		}
		p.mu.Lock()
		pend := e.pendientes[r.ID]
		switch {
		case pend == nil: // nadie espera ese ID
		case r.Parcial:
			pend.avance = r // el pedido sigue pendiente
		default:
			delete(e.pendientes, r.ID) // una sola respuesta final por pedido
			pend.final <- r            // el canal tiene sitio para 1: no bloquea
		}
		p.mu.Unlock()
	}
}

// latir manda un mensaje periódico. Tiene que ser un mensaje normal y no un
// ping del protocolo WebSocket: Chrome solo reinicia el reloj de inactividad de
// la extensión con mensajes que llegan a su código.
func (p *Puente) latir(e *extension) {
	t := time.NewTicker(p.latido)
	defer t.Stop()
	for {
		// select espera al primero de varios canales que tenga algo.
		select {
		case <-e.cerrada:
			return
		case <-t.C:
			if e.enviar(map[string]string{"tipo": "ping"}) != nil {
				return
			}
		}
	}
}

// enviar usa su propio context: si se usara el de la petición HTTP, que un
// cliente cancele cerraría el WebSocket para todos.
func (e *extension) enviar(v any) error {
	ctx, cancelar := context.WithTimeout(context.Background(), esperaEnvio)
	defer cancelar()
	return wsjson.Write(ctx, e.conn, v)
}

func (p *Puente) atenderPedido(w http.ResponseWriter, r *http.Request) {
	// El proceso MCP no manda Origin; si viene, la petición sale de un navegador.
	if _, hay := r.Header["Origin"]; hay {
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	}
	clave, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !p.claveValida(clave) {
		http.Error(w, "clave incorrecta", http.StatusUnauthorized)
		return
	}
	var ped Pedido
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maximoPedido)).Decode(&ped); err != nil {
		http.Error(w, "pedido ilegible: "+err.Error(), http.StatusBadRequest)
		return
	}
	resp := p.despachar(r.Context(), ped)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.Printf("puente: no se pudo entregar la respuesta: %v", err)
	}
}

// despachar manda el pedido una sola vez y espera la respuesta. Nunca reintenta:
// repetir un clic o un envío puede hacer daño.
func (p *Puente) despachar(ctx context.Context, ped Pedido) Respuesta {
	original := ped.ID
	pend := &pendiente{final: make(chan Respuesta, 1)}
	// fallo devuelve el error junto con los pasos que se alcanzaron a hacer.
	fallo := func(msg string) Respuesta {
		p.mu.Lock()
		r := pend.avance
		p.mu.Unlock()
		r.ID, r.Error, r.Parcial = original, msg, false
		return r
	}

	// Si no hay extensión, se espera a que llegue. Todavía no se mandó nada, así
	// que esperar no puede repetir ninguna acción.
	plazo := time.After(p.espera) // canal que recibe algo cuando pasa el tiempo
	var e *extension
	for e == nil {
		// Si quien pidió ya se fue, el pedido no debe ejecutarse a sus espaldas.
		if ctx.Err() != nil {
			return fallo(errSinExtension)
		}
		p.mu.Lock()
		e = p.ext
		llegada := p.llegada
		if e != nil {
			p.ultimo++
			ped.ID = strconv.Itoa(p.ultimo)
			e.pendientes[ped.ID] = pend
		}
		p.mu.Unlock()
		if e != nil {
			break
		}
		select {
		case <-llegada:
		case <-ctx.Done():
		case <-plazo:
			return fallo(errSinExtension)
		}
	}
	defer func() {
		p.mu.Lock()
		delete(e.pendientes, ped.ID)
		p.mu.Unlock()
	}()

	if err := e.enviar(ped); err != nil {
		return fallo(errDesconexion)
	}
	ctx, cancelar := context.WithTimeout(ctx, p.limite)
	defer cancelar()

	var r Respuesta
	select {
	case r = <-pend.final:
	case <-e.cerrada:
		// La respuesta pudo llegar justo antes del corte.
		select {
		case r = <-pend.final:
		default:
			return fallo(errDesconexion)
		}
	case <-ctx.Done():
		// Quien pidió recibirá un error: la extensión no debe seguir (podría
		// ejecutar algo aprobado tarde). Va aparte para no demorar la respuesta.
		go e.enviar(map[string]string{"tipo": "cancelar", "id": ped.ID})
		return fallo(errTiempo)
	}
	r.ID = original
	return r
}
