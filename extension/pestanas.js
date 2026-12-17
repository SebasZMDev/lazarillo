// La pestaña de trabajo de cada sesión y su conexión con chrome.debugger.
// Recibe el objeto chrome por parámetro para poder probarlo con node.
import { esWeb } from './util.js';

const CLAVE = 'pestanas'; // en storage.session: {sesion: tabId}
const SOLTADA = 'se canceló la depuración de Chrome (el aviso de la barra superior); no se siguió: revisa la pestaña y repite si quieres continuar';
const CERRADA = 'la pestaña de trabajo se cerró a mitad del pedido; repite para abrir otra';

export function crearPestanas(chrome) {
  const estados = new Map(); // tabId → estado mientras está depurada
  let escritura = Promise.resolve();

  const estadoNuevo = () => ({
    mundo: null,          // contexto aislado del documento actual
    cargando: new Set(),  // marcos que están cargando
    dialogos: [],         // descartados y aún sin informar
    ventanas: [],         // direcciones abiertas en otra pestaña, sin informar
    pendiente: null,      // diálogo abierto mientras no había pedido
    abortar: null,        // del pedido en curso
    pausada: null,        // quien atiende las peticiones pausadas en un paso
  });

  async function descartar(tabId, estado, dialogo) {
    estado.dialogos.push(dialogo);
    try {
      // Siempre se cancela: aceptar podría confirmar un borrado o una compra.
      await chrome.debugger.sendCommand({ tabId }, 'Page.handleJavaScriptDialog', { accept: false });
    } catch {
      // ya se había cerrado
    }
  }

  chrome.debugger.onEvent.addListener(({ tabId }, metodo, datos) => {
    const estado = estados.get(tabId);
    if (!estado) return;
    if (metodo === 'Fetch.requestPaused') {
      if (estado.pausada) estado.pausada(datos);
      else {
        // Nadie lo vigila: un DELETE no pasa.
        const borra = datos.request.method.toUpperCase() === 'DELETE';
        chrome.debugger.sendCommand({ tabId }, borra ? 'Fetch.failRequest' : 'Fetch.continueRequest',
          { requestId: datos.requestId, ...(borra && { errorReason: 'BlockedByClient' }) }).catch(() => {});
      }
    }
    if (metodo === 'Page.frameStartedLoading') estado.cargando.add(datos.frameId);
    if (metodo === 'Page.frameStoppedLoading') estado.cargando.delete(datos.frameId);
    // Sin pedido en curso es la persona quien abre pestañas.
    if (metodo === 'Page.windowOpen' && estado.abortar) estado.ventanas.push(datos.url);
    if (metodo === 'Page.javascriptDialogClosed') estado.pendiente = null;
    if (metodo === 'Page.javascriptDialogOpening') {
      const dialogo = { tipo: datos.type, mensaje: datos.message };
      // Sin pedido en curso es la persona quien usa la pestaña: no se toca.
      if (estado.abortar) descartar(tabId, estado, dialogo);
      else estado.pendiente = dialogo;
    }
  });

  chrome.debugger.onDetach.addListener(({ tabId }, motivo) => {
    const estado = estados.get(tabId);
    estados.delete(tabId);
    estado?.abortar?.(motivo === 'target_closed' ? CERRADA : SOLTADA);
  });

  const leerMapa = async () => (await chrome.storage.session.get(CLAVE))[CLAVE] || {};

  // Dos sesiones pueden anotar a la vez: las escrituras van una tras otra.
  function anotar(sesion, tabId) {
    escritura = escritura.catch(() => {}).then(async () => {
      await chrome.storage.session.set({ [CLAVE]: { ...(await leerMapa()), [sesion]: tabId } });
    });
    return escritura;
  }

  async function pestanaDe(sesion, paraAbrir) {
    const id = (await leerMapa())[sesion];
    if (id !== undefined) {
      try {
        const pestana = await chrome.tabs.get(id);
        const url = pestana.pendingUrl || pestana.url;
        // Una página interna de Chrome no se toca: para abrir se usa otra.
        if (!paraAbrir || esWeb(url) || url === 'about:blank') return pestana;
      } catch {
        // la cerraron
      }
    }
    const nueva = await chrome.tabs.create({ url: 'about:blank', active: true });
    await anotar(sesion, nueva.id);
    return nueva;
  }

  async function conectar(tabId) {
    if (estados.has(tabId)) return estados.get(tabId);
    const estado = estadoNuevo();
    estados.set(tabId, estado);
    try {
      let errorAlUnir;
      try {
        await chrome.debugger.attach({ tabId }, '1.3');
      } catch (e) {
        // Puede que ya estuviera unida por nosotros: lo dirá Page.enable.
        errorAlUnir = e;
      }
      try {
        await chrome.debugger.sendCommand({ tabId }, 'Page.enable');
      } catch (e) {
        throw errorAlUnir || e;
      }
      // La pestaña se comporta como enfocada aunque la persona mire otra.
      await chrome.debugger.sendCommand({ tabId }, 'Emulation.setFocusEmulationEnabled', { enabled: true });
    } catch (e) {
      estados.delete(tabId);
      throw new Error(`no se pudo controlar la pestaña de trabajo (¿es una página interna de Chrome o tiene otro depurador?): ${e.message}`);
    }
    return estado;
  }

  async function tomar(sesion, { paraAbrir, abortar }) {
    const pestana = await pestanaDe(sesion, paraAbrir);
    const tabId = pestana.id;
    const url = pestana.pendingUrl || pestana.url;
    if (!esWeb(url) && url !== 'about:blank') {
      throw new Error('la pestaña de trabajo no está en una página http o https; no se actúa ahí: usa abrir');
    }
    const estado = await conectar(tabId);
    estado.abortar = abortar;
    estado.ventanas = [];
    if (estado.pendiente) {
      const dialogo = estado.pendiente;
      estado.pendiente = null;
      await descartar(tabId, estado, dialogo);
    }
    return {
      estado,
      enviar: (metodo, parametros) => chrome.debugger.sendCommand({ tabId }, metodo, parametros),
      info: () => chrome.tabs.get(tabId),
      // En una ventana minimizada una pestaña nueva no tiene tamaño: no se le
      // puede hacer clic ni tomar foto.
      activar: async () => {
        const t = await chrome.tabs.update(tabId, { active: true });
        if (t?.windowId === undefined) return;
        const ventana = await chrome.windows.get(t.windowId);
        if (ventana.state === 'minimized') await chrome.windows.update(t.windowId, { state: 'normal' });
      },
      // Solo si sigue siendo suya: otro pedido pudo tomarla después.
      soltar: () => { if (estado.abortar === abortar) estado.abortar = null; },
      // Cierra la pestaña de trabajo. Antes se suelta el pedido: al cerrarla, Chrome
      // avisa de que se soltó la depuración y eso cancelaría un pedido que salió bien.
      cerrar: async () => {
        if (estado.abortar === abortar) estado.abortar = null;
        await chrome.tabs.remove(tabId);
      },
    };
  }

  return { tomar };
}
