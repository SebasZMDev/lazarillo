import test from 'node:test';
import assert from 'node:assert/strict';
import { crearConexion } from '../conexion.js';

const tic = () => new Promise((r) => setImmediate(r));

function montar(opciones = {}) {
  const sockets = [];
  const relojes = [];
  const conexion = crearConexion({
    crearSocket: () => {
      const s = { readyState: 1, enviados: [], send: (d) => s.enviados.push(JSON.parse(d)), close() {} };
      sockets.push(s);
      return s;
    },
    leerClave: async () => 'secreta',
    programar: (f, ms) => { const r = { f, ms }; relojes.push(r); return r; },
    cancelar: () => {},
    ejecutar: async () => ({ resultados: [] }),
    ...opciones,
  });
  const llega = (s, m) => s.onmessage({ data: JSON.stringify(m) });
  return { conexion, sockets, relojes, llega };
}

const pedido = (id, sesion = 's') => ({ id, sesion, pasos: [{ accion: 'ver' }] });

// Un ejecutor que se queda esperando hasta que la prueba lo suelta.
function lento() {
  const llamadas = [];
  const ejecutar = (p, control) => new Promise((soltar) => llamadas.push({ p, control, soltar }));
  return { llamadas, ejecutar };
}

test('manda la clave primero e ignora los ping', async () => {
  let veces = 0;
  const { conexion, sockets, llega } = montar({ ejecutar: async () => { veces++; return {}; } });
  await conexion.conectar();
  await conexion.conectar();
  assert.equal(sockets.length, 1);
  sockets[0].onopen();
  llega(sockets[0], { tipo: 'ping' });
  await tic();
  assert.deepEqual(sockets[0].enviados, [{ clave: 'secreta' }]);
  assert.equal(veces, 0);
});

test('envía avances con parcial y luego la respuesta final', async () => {
  const { conexion, sockets, llega } = montar({
    ejecutar: async (_p, { avanzar }) => { avanzar({ resultados: [1] }); return { resultados: [1] }; },
  });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  await tic();
  assert.deepEqual(sockets[0].enviados, [
    { resultados: [1], id: '1', parcial: true },
    { resultados: [1], id: '1' },
  ]);
});

test('los pedidos de una sesión van en cola; los de otra, no', async () => {
  const { llamadas, ejecutar } = lento();
  const { conexion, sockets, llega } = montar({ ejecutar });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  llega(sockets[0], pedido('2'));
  llega(sockets[0], pedido('3', 'otra'));
  await tic();
  assert.deepEqual(llamadas.map((l) => l.p.id), ['1', '3']);
  llamadas[0].soltar({});
  await tic();
  assert.deepEqual(llamadas.map((l) => l.p.id), ['1', '3', '2']);
});

test('la espera crece de 1 a 30 s y vuelve a 1 cuando el puente habla', async () => {
  const { conexion, sockets, relojes, llega } = montar();
  await conexion.conectar();
  const esperas = [];
  for (let i = 0; i < 7; i++) {
    sockets.at(-1).onclose({ code: 1006 });
    esperas.push(relojes.at(-1).ms);
    await relojes.at(-1).f();
  }
  assert.deepEqual(esperas, [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
  llega(sockets.at(-1), { tipo: 'ping' });
  sockets.at(-1).onclose({ code: 1008 });
  assert.equal(relojes.at(-1).ms, 1000);
  assert.match(conexion.estado(), /clave rechazada/);
});

test('al cortarse: se detiene, no responde por la conexión nueva ni repite', async () => {
  const { llamadas, ejecutar } = lento();
  const { conexion, sockets, llega } = montar({ ejecutar });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  llega(sockets[0], pedido('2'));
  await tic();
  sockets[0].onclose({ code: 1006 });
  assert.ok(llamadas[0].control.senal.aborted);
  await conexion.conectar();
  sockets[1].onopen();
  llamadas[0].control.avanzar({ resultados: [] });
  llamadas[0].soltar({ resultados: [] });
  await tic();
  assert.equal(llamadas.length, 1, 'el pedido en cola no debe ejecutarse');
  assert.deepEqual(sockets[1].enviados, [{ clave: 'secreta' }]);
});

test('el plazo aborta, y lo que venció en la cola no se ejecuta', async () => {
  const { llamadas, ejecutar } = lento();
  const { conexion, sockets, relojes, llega } = montar({ ejecutar });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  llega(sockets[0], pedido('2'));
  await tic();
  for (const r of relojes) {
    assert.ok(r.ms < 90_000);
    r.f();
  }
  assert.match(llamadas[0].control.senal.reason, /plazo/);
  llamadas[0].soltar({ resultados: [] });
  await tic();
  assert.equal(llamadas.length, 1);
  assert.equal(sockets[0].enviados.at(-1).id, '2');
  assert.match(sockets[0].enviados.at(-1).error, /plazo/);
});

test('sin clave no conecta', async () => {
  const { conexion, sockets } = montar({ leerClave: async () => '' });
  await conexion.conectar();
  assert.equal(sockets.length, 0);
  assert.equal(conexion.estado(), 'falta la clave');
});

test('cancelar del puente aborta ese pedido y solo ese', async () => {
  const { llamadas, ejecutar } = lento();
  const { conexion, sockets, llega } = montar({ ejecutar });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  llega(sockets[0], pedido('2', 'otra'));
  llega(sockets[0], pedido('3'));
  await tic();
  llega(sockets[0], { tipo: 'cancelar', id: '1' });
  llega(sockets[0], { tipo: 'cancelar', id: '3' });
  assert.ok(llamadas[0].control.senal.aborted);
  assert.ok(!llamadas[1].control.senal.aborted);
  llamadas[0].soltar({});
  await tic();
  assert.equal(llamadas.length, 2, 'el cancelado en cola no se ejecuta');
});

test('cada pedido sabe cuándo vence, antes que el puente', async () => {
  const { llamadas, ejecutar } = lento();
  const { conexion, sockets, llega } = montar({ ejecutar, ahora: () => 1000 });
  await conexion.conectar();
  llega(sockets[0], pedido('1'));
  await tic();
  assert.equal(llamadas[0].control.vence, 81_000);
});

test('solo dice «conectada» cuando el puente acepta la clave', async () => {
  const { conexion, sockets, llega } = montar();
  await conexion.conectar();
  sockets[0].onopen();
  assert.equal(conexion.estado(), 'conectando');
  llega(sockets[0], { tipo: 'aceptada' });
  assert.equal(conexion.estado(), 'conectada');
  sockets[0].onclose({ code: 1006 });
  await conexion.conectar();
  sockets[1].onopen();
  sockets[1].onclose({ code: 1008 });
  assert.match(conexion.estado(), /clave rechazada/);
});

test('sin puente, el estado explica cómo arranca', async () => {
  const { conexion, sockets } = montar();
  await conexion.conectar();
  sockets[0].onclose({ code: 1006 });
  assert.match(conexion.estado(), /navegar/);
  assert.match(conexion.estado(), /lector-web\.exe puente/);
});
