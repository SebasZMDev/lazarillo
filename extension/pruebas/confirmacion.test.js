import test from 'node:test';
import assert from 'node:assert/strict';
import { crearConfirmacion } from '../confirmacion.js';
import { normalizarDominio } from '../util.js';

const URL_CONFIRMAR = 'chrome-extension://abc/confirmar.html';

function montar({ dominios = [], fallaAlAbrir = false, plazo, ahora } = {}) {
  const oyentes = { mensaje: [], cerrada: [] };
  const abiertas = [];
  const quitadas = [];
  const llamadas = [];
  const chrome = {
    runtime: {
      id: 'abc',
      getURL: (r) => `chrome-extension://abc/${r}`,
      onMessage: { addListener: (f) => oyentes.mensaje.push(f) },
    },
    windows: {
      onRemoved: { addListener: (f) => oyentes.cerrada.push(f) },
      async create(opciones) {
        if (fallaAlAbrir) throw new Error('sin ventanas');
        const n = abiertas.length + 1;
        abiertas.push(opciones);
        return { id: 100 + n, tabs: [{ id: 200 + n }] };
      },
      async remove(id) { quitadas.push(id); },
      async update(id, cambios) { llamadas.push([id, cambios]); },
    },
  };
  const { autorizar, exento } = crearConfirmacion(chrome, {
    leerDominios: async () => (typeof dominios === 'function' ? dominios() : dominios), plazo, ahora,
  });
  const enviar = (mensaje, remitente) => new Promise((r) => {
    let contesta = false;
    for (const f of oyentes.mensaje) contesta = f(mensaje, remitente, r) || contesta;
    if (!contesta) r(undefined);
  });
  // La ventana n tal como la vería el service worker.
  const ventana = async (n = 1) => {
    while (abiertas.length < n) await new Promise((r) => setImmediate(r));
    const { url } = abiertas[n - 1];
    const id = new URL(url).searchParams.get('id');
    const remitente = { id: 'abc', url, frameId: 0, tab: { id: 200 + n } };
    return {
      id, remitente,
      pedir: () => enviar({ tipo: 'confirmar-pedir', id }, remitente),
      responder: (aprobado, otro = {}, idOtro = id) =>
        enviar({ tipo: 'confirmar-respuesta', id: idOtro, aprobado }, { ...remitente, ...otro }),
      cerrar: () => oyentes.cerrada.forEach((f) => f(100 + n)),
    };
  };
  return { autorizar, exento, ventana, abiertas, quitadas, llamadas };
}

const accion = {
  tipo: 'clic', descripcion: 'botón «Pagar»', riesgo: 'menciona «pagar»', url: 'https://tienda.test/c', destino: '',
};
const contexto = () => ({ senal: new AbortController().signal });
// Deja pasar las microtareas y dice si la promesa sigue sin resolverse.
async function pendiente(promesa) {
  let hecha = false;
  promesa.then(() => { hecha = true; }, () => { hecha = true; });
  await new Promise((r) => setTimeout(r, 5));
  return !hecha;
}

test('sin riesgo no abre ninguna ventana', async () => {
  const m = montar();
  await m.autorizar({ ...accion, riesgo: '' }, contexto());
  assert.equal(m.abiertas.length, 0);
});

test('con riesgo abre una ventana de la extensión, le da los datos y aprueba', async () => {
  const m = montar();
  const p = m.autorizar(accion, contexto());
  const v = await m.ventana();
  assert.ok(m.abiertas[0].url.startsWith(`${URL_CONFIRMAR}?id=`));
  assert.equal(m.abiertas[0].type, 'popup');
  assert.deepEqual(await v.pedir(), accion);
  await v.responder(true);
  await p;
  assert.deepEqual(m.quitadas, [101]);
});

test('rechazar o cerrar la ventana es «no»', async () => {
  const m = montar();
  const a = m.autorizar(accion, contexto());
  await (await m.ventana(1)).responder(false);
  await assert.rejects(a, /^Error: la persona no lo aprobó$/);
  const b = m.autorizar(accion, contexto());
  const v = await m.ventana(2);
  await v.pedir();
  v.cerrar();
  await assert.rejects(b, /^Error: la persona no lo aprobó$/);
});

test('solo vale la respuesta de esa ventana y para ese pedido', async () => {
  const m = montar();
  const p = m.autorizar(accion, contexto());
  const v = await m.ventana();
  await v.responder(true, { tab: { id: 999 } });                       // otra pestaña
  await v.responder(true, { url: 'https://tienda.test/c' });           // una página web
  await v.responder(true, { url: 'chrome-extension://abc/opciones.html' });
  await v.responder(true, { id: 'otra-extension' });
  await v.responder(true, { tab: undefined });
  await v.responder(true, { frameId: 3 });
  await v.responder(true, {}, 'otro-id');
  await v.responder('sí');                                              // no es true
  await assert.rejects(p, /no lo aprobó/);
});

test('una respuesta ajena no resuelve nada', async () => {
  const m = montar();
  const p = m.autorizar(accion, contexto());
  const v = await m.ventana();
  await v.responder(true, { tab: { id: 999 } });
  assert.ok(await pendiente(p));
  v.cerrar();
  await assert.rejects(p);
});

test('sin respuesta en el plazo es «no», y se cierra la ventana', async () => {
  const m = montar({ plazo: { maximo: 10, minimo: 1, reserva: 1 } });
  await assert.rejects(m.autorizar(accion, contexto()), /la persona no lo aprobó a tiempo/);
  assert.deepEqual(m.quitadas, [101]);
});

test('el tiempo del lote recorta la espera, y sin margen ni se pregunta', async () => {
  const plazo = { maximo: 60_000, minimo: 5, reserva: 1000 };
  const justo = montar({ plazo, ahora: () => 0 });
  await assert.rejects(justo.autorizar(accion, { ...contexto(), vence: 1010 }), /a tiempo/);
  assert.equal(justo.abiertas.length, 1);
  const tarde = montar({ plazo, ahora: () => 0 });
  await assert.rejects(tarde.autorizar(accion, { ...contexto(), vence: 1004 }), /a tiempo/);
  assert.equal(tarde.abiertas.length, 0);
});

test('un «sí» que llega tarde (PC suspendida) no vale', async () => {
  let reloj = 0;
  const m = montar({ ahora: () => reloj });
  const p = m.autorizar(accion, { ...contexto(), vence: 80_000 });
  const v = await m.ventana();
  reloj = 200_000;
  await v.responder(true);
  await assert.rejects(p, /a tiempo/);
});

test('si se aborta el lote, se cierra la ventana y un «sí» posterior no cuenta', async () => {
  const m = montar();
  const control = new AbortController();
  const p = m.autorizar(accion, { senal: control.signal });
  const v = await m.ventana();
  control.abort('se acabó');
  await assert.rejects(p, /se acabó/);
  await v.responder(true);
  assert.deepEqual(m.quitadas, [101]);
});

test('si no se puede abrir la ventana, es «no»', async () => {
  await assert.rejects(montar({ fallaAlAbrir: true }).autorizar(accion, contexto()), /no lo aprobó/);
});

test('dominios sin confirmación: solo el nombre exacto, y no si envía a otro', async () => {
  const m = montar({ dominios: ['tienda.test'] });
  await m.autorizar(accion, contexto());
  assert.equal(m.abiertas.length, 0);
  let n = 0;
  for (const cambio of [
    { url: 'https://tienda.test.malo.com/' }, { url: 'https://malotienda.test/' }, { url: 'https://sub.tienda.test/' },
    { url: 'https://tienda.test@malo.com/' }, { url: 'https://malo.com/tienda.test' }, { url: 'basura' },
    { destino: 'otro.test' },
  ]) {
    const p = m.autorizar({ ...accion, ...cambio }, contexto());
    await (await m.ventana(++n)).responder(false);
    await assert.rejects(p, /no lo aprobó/);
  }
});

test('si no se pueden leer los dominios, pregunta', async () => {
  const m = montar({ dominios: () => { throw new Error('roto'); } });
  const p = m.autorizar(accion, contexto());
  await (await m.ventana()).responder(false);
  await assert.rejects(p);
});

test('normalizarDominio solo admite un nombre de host', () => {
  assert.equal(normalizarDominio(' QA.Empresa.com '), 'qa.empresa.com');
  assert.equal(normalizarDominio('localhost'), 'localhost');
  assert.equal(normalizarDominio('127.0.0.1'), '127.0.0.1');
  for (const mal of ['', 'https://a.com', 'a.com/x', 'a.com:80', '*.a.com', '.a.com', 'a.com.', 'u@a.com', 'a b.com', 'a.com?x']) {
    assert.equal(normalizarDominio(mal), '', mal);
  }
});

test('exento dice si un sitio no necesita confirmación, sin abrir nada', async () => {
  const m = montar({ dominios: ['tienda.test'] });
  assert.equal(await m.exento(accion), true);
  assert.equal(await m.exento({ ...accion, destino: 'otro.test' }), false);
  assert.equal(await m.exento({ ...accion, url: 'https://x.test/' }), false);
  assert.equal(m.abiertas.length, 0);
});

// Chrome puede abrirla detrás de otro programa: el parpadeo en la barra avisa.
test('la ventana de confirmación reclama la atención de la persona', async () => {
  const m = montar();
  const p = m.autorizar(accion, contexto());
  await (await m.ventana()).responder(true);
  await p;
  assert.deepEqual(m.llamadas, [[101, { focused: true, drawAttention: true }]]);
});

test('subir un archivo pregunta aunque el sitio esté sin confirmación', async () => {
  const m = montar({ dominios: ['tienda.test'] });
  const p = m.autorizar({ ...accion, tipo: 'subir', riesgo: 'sube un archivo de tu PC' }, contexto());
  const v = await m.ventana();
  await v.responder(false);
  await assert.rejects(p, /no lo aprobó/);
});
