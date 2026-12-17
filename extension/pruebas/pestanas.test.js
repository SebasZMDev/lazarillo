import test from 'node:test';
import assert from 'node:assert/strict';
import { crearPestanas } from '../pestanas.js';

function chromeFalso() {
  const guardado = {};
  const abiertas = new Map();
  const ordenes = [];
  let siguiente = 1;
  const evento = () => {
    const oyentes = [];
    return { addListener: (f) => oyentes.push(f), lanzar: (...a) => oyentes.forEach((f) => f(...a)) };
  };
  return {
    guardado, abiertas, ordenes,
    storage: { session: {
      get: async (k) => (k in guardado ? { [k]: guardado[k] } : {}),
      set: async (o) => { Object.assign(guardado, o); },
    } },
    tabs: {
      get: async (id) => {
        if (!abiertas.has(id)) throw new Error('No tab with id');
        return abiertas.get(id);
      },
      create: async ({ url }) => {
        const t = { id: siguiente++, url };
        abiertas.set(t.id, t);
        return t;
      },
      update: async () => {},
      remove: async (id) => { abiertas.delete(id); },
    },
    debugger: {
      attach: async () => {},
      sendCommand: async (_t, metodo, parametros) => { ordenes.push([metodo, parametros]); return {}; },
      onEvent: evento(),
      onDetach: evento(),
    },
  };
}

const nada = { paraAbrir: false, abortar: () => {} };

test('una pestaña por sesión; si se cierra, otra', async () => {
  const chrome = chromeFalso();
  const p = crearPestanas(chrome);
  await p.tomar('a', nada);
  await p.tomar('a', nada);
  await p.tomar('b', nada);
  assert.deepEqual(chrome.guardado, { pestanas: { a: 1, b: 2 } });
  chrome.abiertas.delete(1);
  chrome.debugger.onDetach.lanzar({ tabId: 1 }, 'target_closed');
  await p.tomar('a', nada);
  assert.deepEqual(chrome.guardado.pestanas, { a: 3, b: 2 });
});

test('no actúa en páginas que no son http; para abrir usa otra pestaña', async () => {
  const chrome = chromeFalso();
  const p = crearPestanas(chrome);
  await p.tomar('a', nada);
  chrome.abiertas.get(1).url = 'chrome://settings/';
  await assert.rejects(p.tomar('a', nada), /http/);
  await p.tomar('a', { ...nada, paraAbrir: true });
  assert.equal(chrome.guardado.pestanas.a, 2);
});

test('cancela los diálogos solo durante un pedido, y nunca los acepta', async () => {
  const chrome = chromeFalso();
  const p = crearPestanas(chrome);
  const tab = await p.tomar('a', nada);
  const abrir = () => chrome.debugger.onEvent.lanzar({ tabId: 1 }, 'Page.javascriptDialogOpening', { type: 'confirm', message: '¿?' });
  const respuestas = () => chrome.ordenes.filter(([m]) => m === 'Page.handleJavaScriptDialog').map(([, x]) => x.accept);

  abrir();
  assert.deepEqual(respuestas(), [false]);
  assert.equal(tab.estado.dialogos.length, 1);

  tab.soltar();
  abrir(); // la persona usa la pestaña
  assert.deepEqual(respuestas(), [false]);
  await p.tomar('a', nada); // el pedido siguiente lo encuentra abierto
  assert.deepEqual(respuestas(), [false, false]);
});

test('si la persona cancela la depuración, aborta con un mensaje claro', async () => {
  const chrome = chromeFalso();
  let motivo;
  await crearPestanas(chrome).tomar('a', { paraAbrir: false, abortar: (m) => { motivo = m; } });
  chrome.debugger.onDetach.lanzar({ tabId: 1 }, 'canceled_by_user');
  assert.match(motivo, /canceló la depuración/);
});

test('soltar tarde no le quita el pedido a quien tomó la pestaña después', async () => {
  const chrome = chromeFalso();
  const p = crearPestanas(chrome);
  const vieja = await p.tomar('a', { ...nada, abortar: () => {} });
  let motivo;
  await p.tomar('a', { paraAbrir: false, abortar: (m) => { motivo = m; } });
  vieja.soltar();
  chrome.debugger.onDetach.lanzar({ tabId: 1 }, 'canceled_by_user');
  assert.match(motivo || '', /canceló/);
});

test('petición pausada: la atiende el pedido; si no hay quien, un DELETE se bloquea', async () => {
  const chrome = chromeFalso();
  const tab = await crearPestanas(chrome).tomar('a', nada);
  const llega = (method, requestId) => chrome.debugger.onEvent.lanzar({ tabId: 1 }, 'Fetch.requestPaused', { requestId, request: { method } });
  const red = () => chrome.ordenes.filter(([m]) => m.startsWith('Fetch.')).map(([m, x]) => [m, x.requestId]);
  llega('DELETE', 'a');
  llega('GET', 'b');
  assert.deepEqual(red(), [['Fetch.failRequest', 'a'], ['Fetch.continueRequest', 'b']]);
  const vistas = [];
  tab.estado.pausada = (d) => vistas.push(d.requestId);
  llega('DELETE', 'c');
  assert.deepEqual(vistas, ['c']);
  assert.equal(red().length, 2);
});

test('anota las pestañas que se abren solo mientras hay un pedido', async () => {
  const chrome = chromeFalso();
  const p = crearPestanas(chrome);
  const tab = await p.tomar('a', nada);
  const abre = (url) => chrome.debugger.onEvent.lanzar({ tabId: 1 }, 'Page.windowOpen', { url });
  abre('http://uno.test/');
  assert.deepEqual(tab.estado.ventanas, ['http://uno.test/']);
  tab.soltar();
  abre('http://la-persona.test/');
  assert.equal(tab.estado.ventanas.length, 1);
  await p.tomar('a', nada); // lo de un pedido anterior no pasa al siguiente
  assert.deepEqual(tab.estado.ventanas, []);
});

test('al activar, restaura la ventana minimizada (si no, la pestaña no tiene tamaño)', async () => {
  const chrome = chromeFalso();
  const cambios = [];
  let estadoVentana = 'minimized';
  chrome.windows = {
    get: async () => ({ state: estadoVentana }),
    update: async (id, x) => { cambios.push([id, x]); estadoVentana = x.state; },
  };
  chrome.tabs.update = async (id) => ({ id, windowId: 9 });
  const tab = await crearPestanas(chrome).tomar('a', nada);
  await tab.activar();
  await tab.activar();
  assert.deepEqual(cambios, [[9, { state: 'normal' }]]);
});

test('cerrar quita la pestaña sin cancelar el pedido que salió bien', async () => {
  const chrome = chromeFalso();
  const orig = chrome.tabs.remove;
  // Al cerrar, Chrome avisa de la desconexión: debe llegar con el pedido ya soltado.
  chrome.tabs.remove = async (id) => {
    await orig(id);
    chrome.debugger.onDetach.lanzar({ tabId: id }, 'target_closed');
  };
  const p = crearPestanas(chrome);
  let aborto = '';
  const tab = await p.tomar('a', { paraAbrir: false, abortar: (m) => { aborto = m; } });
  await tab.cerrar();
  assert.equal(chrome.abiertas.has(1), false, 'la pestaña se cerró');
  assert.equal(aborto, '', 'el pedido no se canceló');
});
