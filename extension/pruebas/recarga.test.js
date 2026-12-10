import test from 'node:test';
import assert from 'node:assert/strict';
import { crearRecarga } from '../recarga.js';

function montar() {
  const m = { codigo: 'v1', ocupada: false, recargas: 0 };
  m.revisar = crearRecarga({
    leer: async () => m.codigo, ocupada: () => m.ocupada, recargar: () => { m.recargas++; },
  });
  return m;
}

test('recarga solo cuando cambian los archivos', async () => {
  const m = montar();
  await m.revisar();
  await m.revisar();
  assert.equal(m.recargas, 0);
  m.codigo = 'v2';
  await m.revisar();
  assert.equal(m.recargas, 1);
});

test('con un pedido en curso espera a que termine', async () => {
  const m = montar();
  await m.revisar();
  m.codigo = 'v2';
  m.ocupada = true;
  await m.revisar();
  assert.equal(m.recargas, 0);
  m.ocupada = false;
  await m.revisar();
  assert.equal(m.recargas, 1);
});
