// Pide a la persona que apruebe una acción, en una ventana propia de la
// extensión: ni la página ni Claude (que solo maneja la pestaña de trabajo)
// pueden pulsarla. Todo lo que no sea un «sí» de esa ventana es «no».
// Recibe el objeto chrome por parámetro para poder probarlo con node.

// El lote vence a los 80 s (conexion.js) y el puente espera 90: ese plazo no se
// pausa. La persona tiene como mucho 60 s, y nunca más de lo que le queda al
// lote menos la reserva para actuar y contestar.
export const PLAZO = { maximo: 60_000, minimo: 5_000, reserva: 5_000 };

const NO = 'la persona no lo aprobó';
const TARDE = 'la persona no lo aprobó a tiempo';

export function crearConfirmacion(chrome, { leerDominios, plazo = PLAZO, ahora = Date.now }) {
  const pedidos = new Map(); // id → {accion, ventana, contestar}
  const pagina = chrome.runtime.getURL('confirmar.html');

  // Solo la ventana que se abrió para ese pedido puede leerlo o contestarlo.
  async function pedidoDe(mensaje, remitente) {
    const pedido = pedidos.get(mensaje?.id);
    if (!pedido || remitente.id !== chrome.runtime.id || remitente.frameId !== 0 ||
        remitente.url !== `${pagina}?id=${mensaje.id}`) return null;
    const ventana = await pedido.ventana;
    return remitente.tab?.id === ventana.tabs[0].id ? pedido : null;
  }

  chrome.runtime.onMessage.addListener((mensaje, remitente, responder) => {
    if (mensaje?.tipo === 'confirmar-pedir') {
      pedidoDe(mensaje, remitente).then((p) => responder(p?.accion), () => responder());
      return true; // se contesta más tarde
    }
    if (mensaje?.tipo === 'confirmar-respuesta') {
      pedidoDe(mensaje, remitente).then((p) => p?.contestar(mensaje.aprobado === true ? '' : NO), () => {});
    }
    return false;
  });

  chrome.windows.onRemoved.addListener((idVentana) => {
    for (const p of pedidos.values()) {
      p.ventana.then((v) => { if (v.id === idVentana) p.contestar(NO); }, () => {});
    }
  });

  // La lista solo se edita en las opciones. Se compara el nombre de host entero.
  async function sinPreguntar(accion) {
    if (accion.destino) return false; // iría a otro sitio
    if (accion.tipo === 'subir') return false; // un archivo sale de la PC
    try {
      const { hostname } = new URL(accion.url);
      return (await leerDominios()).includes(hostname);
    } catch {
      return false;
    }
  }

  async function autorizar(accion, { senal, vence = Infinity }) {
    if (!accion.riesgo || await sinPreguntar(accion)) return;
    const limite = vence - plazo.reserva;
    const espera = Math.min(plazo.maximo, limite - ahora());
    if (espera < plazo.minimo) {
      throw new Error(`${TARDE}: no quedaba tiempo para preguntarle; repite ese paso en un pedido aparte`);
    }
    if (senal.aborted) throw new Error(senal.reason);

    const id = crypto.randomUUID();
    const ventana = chrome.windows.create({ url: `${pagina}?id=${id}`, type: 'popup', width: 480, height: 560, focused: true });
    // Con Chrome minimizado se abre detrás y sin avisar: que parpadee en la barra.
    ventana.then((v) => chrome.windows.update(v.id, { focused: true, drawAttention: true })).catch(() => {});
    let reloj;
    let abortar;
    try {
      const motivo = await new Promise((contestar) => {
        pedidos.set(id, { accion, ventana, contestar });
        reloj = setTimeout(() => contestar(TARDE), espera);
        abortar = () => contestar(senal.reason);
        senal.addEventListener('abort', abortar);
        ventana.catch((e) => contestar(`${NO}: no se pudo abrir la ventana de confirmación (${e.message})`));
      });
      if (senal.aborted) throw new Error(senal.reason);
      if (motivo) throw new Error(motivo);
      // El reloj puede atrasarse si la PC se suspendió: se mira la hora.
      if (ahora() >= limite) throw new Error(TARDE);
    } finally {
      clearTimeout(reloj);
      senal.removeEventListener('abort', abortar);
      pedidos.delete(id);
      ventana.then((v) => chrome.windows.remove(v.id)).catch(() => {}); // quizá ya la cerraron
    }
  }

  return { autorizar, exento: sinPreguntar };
}
