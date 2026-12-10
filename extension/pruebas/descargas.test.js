import test from 'node:test';
import assert from 'node:assert/strict';
import { crearDescargas } from '../descargas.js';

function chromeFalso(items) {
  const guardado = {};
  const busquedas = [];
  return {
    busquedas,
    storage: { session: {
      get: async (k) => ({ [k]: guardado[k] }),
      set: async (x) => Object.assign(guardado, x),
    } },
    downloads: { search: async (q) => { busquedas.push(q); return items; } },
  };
}

test('solo lista lo bajado desde el primer pedido de la sesión', async () => {
  let hora = 1000;
  const chrome = chromeFalso([]);
  const d = crearDescargas(chrome, { ahora: () => hora });
  await d.marcar('a');
  hora = 9000;
  await d.marcar('a');
  assert.equal(await d.listar('a'), 'no hay descargas desde que empezó esta sesión');
  assert.equal(chrome.busquedas[0].startedAfter, new Date(1000).toISOString());
});

test('dice nombre, estado, tamaño, ruta y sitio, sin la URL entera', async () => {
  const chrome = chromeFalso([{
    filename: 'C:\\Users\\x\\Downloads\\factura.pdf', state: 'complete', fileSize: 2048,
    finalUrl: 'https://tienda.test/f?token=secreto',
  }, { filename: '', state: 'in_progress', fileSize: -1, finalUrl: 'blob:https://tienda.test/1' }]);
  const d = crearDescargas(chrome);
  await d.marcar('a');
  const salida = await d.listar('a');
  assert.match(salida, /factura\.pdf · completa · 2 KB · de tienda\.test/);
  assert.match(salida, /C:\\Users\\x\\Downloads\\factura\.pdf/);
  assert.doesNotMatch(salida, /secreto/);
  assert.match(salida, /\(sin nombre aún\) · en curso/);
});

test('dos sesiones que empiezan a la vez conservan su marca', async () => {
  const chrome = chromeFalso([]);
  const d = crearDescargas(chrome, { ahora: () => 5 });
  await Promise.all([d.marcar('a'), d.marcar('b')]);
  assert.deepEqual(Object.keys((await chrome.storage.session.get('inicios')).inicios).sort(), ['a', 'b']);
});
