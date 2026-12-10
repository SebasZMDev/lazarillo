// Service worker: junta las piezas con las API de Chrome.
import { crearConexion } from './conexion.js';
import { crearConfirmacion } from './confirmacion.js';
import { crearDescargas } from './descargas.js';
import { ejecutarLote } from './pasos.js';
import { crearPestanas } from './pestanas.js';
import { crearRecarga } from './recarga.js';

const pestanas = crearPestanas(chrome);
const descargas = crearDescargas(chrome);
const { autorizar, exento } = crearConfirmacion(chrome, {
  leerDominios: async () => (await chrome.storage.local.get('dominios')).dominios || [],
});
let fuente; // pagina.js, como texto, para evaluarlo en cada documento

async function ejecutar(pedido, control) {
  fuente ||= await (await fetch(chrome.runtime.getURL('pagina.js'))).text();
  return ejecutarLote(pedido, control, { pestanas, fuente, autorizar, exento, descargas });
}

const conexion = crearConexion({
  crearSocket: (url) => new WebSocket(url),
  leerClave: async () => (await chrome.storage.local.get('clave')).clave,
  ejecutar,
});

// Chrome duerme el service worker si no hay actividad; la alarma lo despierta.
// Con la conexión abierta, el ping del puente lo mantiene vivo.
chrome.alarms.create('reconectar', { periodInMinutes: 0.5 });
const ARCHIVOS = ['manifest.json', 'fondo.js', 'conexion.js', 'confirmacion.js', 'confirmar.html',
  'confirmar.js', 'descargas.js', 'pagina.js', 'pasos.js', 'pestanas.js', 'recarga.js', 'util.js', 'opciones.html', 'marca.css', 'opciones.js'];
const revisarCambios = crearRecarga({
  leer: async () => (await Promise.all(ARCHIVOS.map(
    async (a) => (await fetch(chrome.runtime.getURL(a), { cache: 'no-store' })).text()))).join('\0'),
  ocupada: conexion.ocupada,
  recargar: () => chrome.runtime.reload(),
});
const vigilar = () => revisarCambios().catch((e) => console.error('lector-web:', e.message));
vigilar();

chrome.alarms.onAlarm.addListener(() => { conexion.conectar(); vigilar(); });
chrome.runtime.onStartup.addListener(() => conexion.conectar());
chrome.runtime.onInstalled.addListener(() => conexion.conectar());

chrome.storage.onChanged.addListener((cambios, zona) => {
  if (zona === 'local' && cambios.clave) conexion.reconectar();
});
chrome.runtime.onMessage.addListener((mensaje, _remitente, responder) => {
  if (mensaje === 'estado') responder(conexion.estado());
});
chrome.action.onClicked.addListener(() => chrome.runtime.openOptionsPage());

conexion.conectar();
