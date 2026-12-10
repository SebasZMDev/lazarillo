// El WebSocket con el puente: clave, reconexión, cola por sesión y plazo.
// No usa chrome.*: todo llega por parámetros, para poder probarlo con node.

export const URL_PUENTE = 'ws://127.0.0.1:47600/ext';
export const PLAZO_LOTE = 80_000;   // menos que los 90 s del puente
export const ESPERA_MINIMA = 1_000;
export const ESPERA_MAXIMA = 30_000;

const PLAZO_AGOTADO = 'se agotó el plazo de la extensión para este pedido; no se siguió y no se reintentó nada: revisa la pestaña antes de repetir';
const CORTADA = 'se cortó la conexión con el puente';
const CANCELADO = 'el puente canceló el pedido';
const CLAVE_RECHAZADA = 1008; // código de cierre que usa el puente

export function crearConexion({
  crearSocket, leerClave, ejecutar,
  plazo = PLAZO_LOTE, programar = setTimeout, cancelar = clearTimeout, ahora = Date.now,
}) {
  let socket = null;        // el único vigente
  let conectando = false;
  let reintento = null;
  let espera = ESPERA_MINIMA;
  let estado = 'sin conectar';
  const colas = new Map();   // sesion → promesa del último pedido encolado
  const enCurso = new Map(); // AbortController → {s: socket por el que llegó, id}

  async function conectar() {
    if (socket || conectando) return;
    conectando = true;
    cancelar(reintento);
    let clave;
    try {
      clave = await leerClave();
    } finally {
      conectando = false;
    }
    if (!clave) {
      estado = 'falta la clave';
      return;
    }
    const s = crearSocket(URL_PUENTE);
    socket = s;
    estado = 'conectando';
    s.onopen = () => {
      if (s !== socket) return;
      s.send(JSON.stringify({ clave })); // aún no se sabe si la aceptará
    };
    s.onmessage = (evento) => recibir(s, evento.data);
    s.onclose = (evento) => cerrado(s, evento);
  }

  function detener(s) {
    // Lo que llegó por ese socket ya no tiene a quién contestar.
    for (const [control, origen] of enCurso) if (origen.s === s) control.abort(CORTADA);
  }

  function cerrado(s, evento) {
    detener(s);
    if (s !== socket) return;
    socket = null;
    estado = evento?.code === CLAVE_RECHAZADA ? 'clave rechazada: revísala' : 'puente no disponible, reintentando (arranca solo al usar navegar, o con: lector-web.exe puente)';
    reintento = programar(conectar, espera);
    espera = Math.min(espera * 2, ESPERA_MAXIMA);
  }

  function recibir(s, datos) {
    if (s !== socket) return;
    // La espera solo vuelve al mínimo cuando el puente habla: con una clave
    // mala la conexión se abre y se cierra, y no debe insistir cada segundo.
    espera = ESPERA_MINIMA;
    // El puente solo habla si aceptó la clave («aceptada» es lo primero).
    estado = 'conectada';
    let pedido;
    try {
      pedido = JSON.parse(datos);
    } catch {
      return;
    }
    // El puente se rindió o quien pidió se fue: ese lote no debe seguir.
    if (pedido?.tipo === 'cancelar') {
      for (const [control, origen] of enCurso) {
        if (origen.s === s && origen.id === pedido.id) control.abort(CANCELADO);
      }
      return;
    }
    if (!pedido?.id || !pedido.sesion || !Array.isArray(pedido.pasos)) return; // ping o «aceptada»
    encolar(s, pedido);
  }

  // Los ID se reinician con cada puente: una respuesta solo puede salir por el
  // mismo socket por el que llegó su pedido.
  function enviar(s, respuesta) {
    if (s === socket && s.readyState === 1) s.send(JSON.stringify(respuesta));
  }

  function encolar(s, pedido) {
    const control = new AbortController();
    enCurso.set(control, { s, id: pedido.id });
    const vence = ahora() + plazo;
    // El plazo corre desde que llega, igual que el del puente.
    const reloj = programar(() => control.abort(PLAZO_AGOTADO), plazo);

    const turno = async () => {
      if (s !== socket) return; // el puente ya lo dio por perdido: no se ejecuta
      if (control.signal.aborted) {
        enviar(s, { id: pedido.id, error: control.signal.reason });
        return;
      }
      const avanzar = (parcial) => enviar(s, { ...parcial, id: pedido.id, parcial: true });
      let final;
      try {
        final = await ejecutar(pedido, {
          senal: control.signal, abortar: (motivo) => control.abort(motivo), avanzar, vence,
        });
      } catch (e) {
        final = { error: e.message };
      }
      enviar(s, { ...final, id: pedido.id });
    };

    const cola = (colas.get(pedido.sesion) || Promise.resolve())
      .then(turno)
      .catch((e) => console.error('lector-web:', e.message))
      .finally(() => {
        cancelar(reloj);
        enCurso.delete(control);
        if (colas.get(pedido.sesion) === cola) colas.delete(pedido.sesion);
      });
    colas.set(pedido.sesion, cola);
  }

  // Para cuando cambia la clave.
  function reconectar() {
    const viejo = socket;
    socket = null;
    if (viejo) {
      detener(viejo);
      viejo.close();
    }
    espera = ESPERA_MINIMA;
    return conectar();
  }

  return { conectar, reconectar, estado: () => estado, ocupada: () => enCurso.size > 0 };
}
