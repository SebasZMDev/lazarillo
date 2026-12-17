import test from 'node:test';
import assert from 'node:assert/strict';
import { ejecutarLote } from '../pasos.js';

// Una pestaña falsa: «lw» dice qué contesta cada función de la página.
function montar({ lw = {}, url = 'http://sitio.test/', alEnviar, responder = {} } = {}) {
  const ordenes = [];
  const base = {
    captcha: false, foto: { url, lineas: [] }, cambios: 'sin cambios visibles', ver: 'e1 botón «Ir»',
    localizar: { ref: 'r', x: 5, y: 6, descripcion: 'botón «Ir»', riesgo: '', error: '' },
    comprobar: { error: '' },
    apuntar: { ref: 'r2', descripcion: 'campo «Código»', riesgo: 'alto', error: '' },
    foco: { ref: 'f1', descripcion: 'botón «Pagar»', riesgo: 'alto', error: '' },
    rellenar: { error: '' }, elegir: { error: '' }, tapar: true, destapar: true,
  };
  const estado = { mundo: null, cargando: new Set(), dialogos: [] };
  const pestana = {
    estado,
    async enviar(metodo, p) {
      ordenes.push([metodo, p]);
      await alEnviar?.(metodo, p, estado);
      if (metodo === 'Page.getFrameTree') return { frameTree: { frame: { id: 'm', loaderId: 'd', url } } };
      if (metodo === 'Page.createIsolatedWorld') return { executionContextId: 7 };
      if (metodo === 'Runtime.evaluate') {
        assert.equal(p.contextId, 7, 'solo se evalúa en el mundo aislado');
        if (p.returnByValue === false) return { result: { objectId: 'nodo-1' } };
        if (p.expression === 'devicePixelRatio') return { result: { value: 1 } };
        if (p.expression === 'document.readyState') return { result: { value: 'complete' } };
        const f = /^window\.__lw\.(\w+)/.exec(p.expression)?.[1];
        if (!f) return { result: {} };
        ordenes.push([f]);
        const v = f in lw ? lw[f] : base[f];
        return { result: { value: typeof v === 'function' ? v() : v } };
      }
      return responder[metodo] || {};
    },
    info: async () => ({ url, title: 'Sitio' }),
    activar: async () => {},
    soltar: () => {},
    cerrar: async () => { ordenes.push(['cerrar']); },
  };
  const correr = async (pasos, control = new AbortController(), extra = {}) => {
    const avances = [];
    const r = await ejecutarLote(
      { id: '1', sesion: 's', pasos },
      { senal: control.signal, abortar: (m) => control.abort(m), avanzar: (a) => avances.push(a) },
      { pestanas: { tomar: async () => pestana }, fuente: '/*pagina*/', pausa: 1, asentar: 1, esperaTexto: 10, esperaCarga: 10, autorizar: async () => {}, ...extra },
    );
    return { ...r, avances };
  };
  const nombres = () => ordenes.map(([m]) => m);
  return { correr, ordenes, nombres, estado };
}

const raton = (ordenes) => ordenes.filter(([m]) => m === 'Input.dispatchMouseEvent').map(([, p]) => p.type);

test('avance tras cada paso, acumulado, y para en el primer fallo', async () => {
  const { correr, nombres } = montar({ lw: { localizar: { error: 'referencia vieja, usa ver' } } });
  const r = await correr([{ accion: 'ver' }, { accion: 'clic', ref: 'x' }, { accion: 'ver' }]);
  assert.deepEqual(r.avances.map((a) => a.resultados.length), [1, 2]);
  assert.deepEqual(r.resultados.map((x) => x.ok), [true, false]);
  assert.match(r.resultados[1].error, /referencia vieja/);
  assert.equal(nombres().filter((n) => n === 'localizar').length, 2, 'un reintento de localizar');
  assert.equal(nombres().filter((n) => n === 'Page.createIsolatedWorld').length, 1, 'mismo documento, mismo mundo');
  assert.equal(r.url, 'http://sitio.test/');
});

test('clic: comprueba justo antes de pulsar', async () => {
  const { correr, ordenes, nombres } = montar();
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.deepEqual(raton(ordenes), ['mouseMoved', 'mousePressed', 'mouseReleased']);
  const pulsa = ordenes.findIndex(([, p]) => p?.type === 'mousePressed');
  assert.equal(nombres().slice(0, pulsa).lastIndexOf('comprobar'), pulsa - 1);
});

test('si algo tapa el botón al pasar por encima, no pulsa', async () => {
  let veces = 0;
  const { correr, ordenes } = montar({ lw: { comprobar: () => ({ error: ++veces > 1 ? 'tapado' : '' }) } });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.equal(r.resultados[0].error, 'tapado');
  assert.deepEqual(raton(ordenes), ['mouseMoved']);
});

test('con captcha no actúa, pero sí deja leer avisando', async () => {
  const { correr, ordenes } = montar({ lw: { captcha: true } });
  const r = await correr([{ accion: 'ver' }, { accion: 'clic', texto: 'Ir' }]);
  assert.match(r.resultados[0].salida, /captcha/);
  assert.equal(r.resultados[1].error, 'hay un captcha: resuélvelo en la pestaña y repite');
  assert.deepEqual(raton(ordenes), []);
});

test('tecla Enter envía keyDown con texto; una desconocida no envía nada', async () => {
  const { correr, ordenes } = montar();
  const r = await correr([{ accion: 'tecla', valor: 'Enter' }, { accion: 'tecla', valor: 'F5' }]);
  const teclas = ordenes.filter(([m]) => m === 'Input.dispatchKeyEvent').map(([, p]) => [p.type, p.key, p.text]);
  assert.deepEqual(teclas, [['keyDown', 'Enter', '\r'], ['keyUp', 'Enter', undefined]]);
  assert.match(r.resultados[1].error, /tecla no admitida/);
});

test('no actúa fuera de http ni abre otros esquemas', async () => {
  const interna = montar({ url: 'chrome://settings/' });
  assert.match((await interna.correr([{ accion: 'ver' }])).resultados[0].error, /http/);
  assert.ok(!interna.nombres().includes('Runtime.evaluate'));
  const otra = montar();
  assert.match((await otra.correr([{ accion: 'abrir', url: 'file:///c:/x' }])).resultados[0].error, /http/);
  assert.ok(!otra.nombres().includes('Page.navigate'));
});

test('un confirm cancelado hace fallar el paso; un alert solo se anota', async () => {
  for (const [tipo, ok] of [['confirm', false], ['alert', true]]) {
    const { correr } = montar({
      alEnviar: (_m, p, estado) => {
        if (p?.type === 'mouseReleased') estado.dialogos.push({ tipo, mensaje: '¿Borrar?' });
      },
    });
    const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
    assert.equal(r.resultados[0].ok, ok);
    assert.match(r.resultados[0].salida, /se canceló: «¿Borrar\?»/);
  }
});

test('al abortar con una orden colgada, responde y no envía nada más', async () => {
  const control = new AbortController();
  const { correr, ordenes } = montar({
    alEnviar: (m) => {
      if (m !== 'Page.getFrameTree') return undefined;
      setImmediate(() => control.abort('se acabó'));
      return new Promise(() => {});
    },
  });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }, { accion: 'ver' }], control);
  assert.deepEqual(r.resultados.map((x) => x.error), ['se acabó']);
  assert.equal(ordenes.length, 1);
});

test('esperar vence con un mensaje', async () => {
  const { correr } = montar({ lw: { buscar: 'sin coincidencias' } });
  const r = await correr([{ accion: 'esperar', texto: 'Listo' }]);
  assert.match(r.resultados[0].error, /no apareció/);
});

const posicion = (ordenes, prueba) => ordenes.findIndex(([m, p]) => prueba(m, p));
const teclas = (ordenes) => ordenes.filter(([m]) => m === 'Input.dispatchKeyEvent').map(([, p]) => p.type);

for (const [accion, funcion] of [['escribir', 'rellenar'], ['elegir', 'elegir']]) {
  test(`${accion}: pasa por la autorización con el destino resuelto y actúa sobre esa ref`, async () => {
    const vistas = [];
    const { correr, ordenes, nombres } = montar({ lw: { [funcion]: { error: '' } } });
    const r = await correr([{ accion, texto: 'Código', valor: 'x1' }], undefined, {
      autorizar: async (a) => {
        assert.ok(!nombres().includes(funcion), 'se autoriza antes de tocar la página');
        vistas.push(a);
      },
    });
    assert.ok(r.resultados[0].ok, r.resultados[0].error);
    assert.deepEqual(vistas.map((a) => [a.tipo, a.descripcion, a.riesgo, a.ref]), [[accion, 'campo «Código»', 'alto', 'r2']]);
    const [, p] = ordenes.find(([m, x]) => m === 'Runtime.evaluate' && x.expression.startsWith(`window.__lw.${funcion}(`));
    assert.equal(p.expression, `window.__lw.${funcion}(...["r2","","x1"])`);
  });

  test(`${accion}: sin autorización no se toca la página`, async () => {
    const { correr, nombres } = montar();
    const r = await correr([{ accion, texto: 'Código', valor: 'x1' }], undefined, {
      autorizar: async () => { throw new Error('no aprobado'); },
    });
    assert.equal(r.resultados[0].error, 'no aprobado');
    assert.ok(!nombres().includes(funcion));
  });
}

test('tecla: autoriza con el elemento que tiene el foco', async () => {
  const vistas = [];
  const { correr } = montar();
  await correr([{ accion: 'tecla', valor: 'Enter' }], undefined, { autorizar: async (a) => vistas.push(a) });
  assert.deepEqual(vistas.map((a) => [a.tipo, a.tecla, a.descripcion, a.riesgo, a.ref]),
    [['tecla', 'Enter', 'botón «Pagar»', 'alto', 'f1']]);
});

test('tecla: si el foco cambia mientras se autoriza, no se pulsa', async () => {
  let ref = 'f1';
  const { correr, ordenes } = montar({ lw: { foco: () => ({ ref, descripcion: 'botón', riesgo: '', error: '' }) } });
  const r = await correr([{ accion: 'tecla', valor: 'Enter' }], undefined, { autorizar: async () => { ref = 'f2'; } });
  assert.match(r.resultados[0].error, /foco cambió/);
  assert.deepEqual(teclas(ordenes), []);
});

for (const [accion, pulsada, suelta] of [
  [{ accion: 'clic', texto: 'Ir' }, 'mousePressed', 'mouseReleased'],
  [{ accion: 'tecla', valor: 'Enter' }, 'keyDown', 'keyUp'],
]) {
  test(`si se aborta tras ${pulsada}, igual se envía ${suelta} y dice que se hizo`, async () => {
    const control = new AbortController();
    const { correr, ordenes } = montar({
      alEnviar: (_m, p) => {
        if (p?.type !== pulsada) return undefined;
        setImmediate(() => control.abort('se acabó'));
        return new Promise(() => {});
      },
    });
    const r = await correr([accion], control);
    assert.ok(posicion(ordenes, (_m, p) => p?.type === suelta) > 0);
    assert.match(r.resultados[0].error, /sí se (hizo|envió).*se acabó/);
  });
}

test('si falla la espera tras el clic, dice que el clic se hizo', async () => {
  let pulsado = false;
  const { correr } = montar({
    alEnviar: (m, p) => {
      if (p?.type === 'mouseReleased') pulsado = true;
      else if (pulsado && m === 'Page.getFrameTree') throw new Error('Detached while handling command.');
    },
  });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.match(r.resultados[0].error, /el clic sí se hizo.*se perdió el control/);
});

test('si el clic hace aparecer un captcha, el paso lo dice', async () => {
  let veces = 0;
  const { correr } = montar({ lw: { captcha: () => ++veces > 1 } });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.ok(r.resultados[0].ok);
  assert.match(r.resultados[0].salida, /hay un captcha/);
});

test('si se aborta mientras se toma la pestaña, se suelta al terminar', async () => {
  const control = new AbortController();
  let entregar;
  let sueltas = 0;
  const lote = ejecutarLote({ id: '1', sesion: 's', pasos: [{ accion: 'ver' }] },
    { senal: control.signal, abortar: () => {}, avanzar: () => {} },
    { pestanas: { tomar: () => new Promise((r) => { entregar = r; }) }, fuente: '' });
  control.abort('se acabó');
  await assert.rejects(lote, /se acabó/);
  entregar({ soltar: () => sueltas++ });
  await new Promise((r) => setImmediate(r));
  assert.equal(sueltas, 1);
});

test('sin quien autorice, lo riesgoso no se ejecuta', async () => {
  const { correr, ordenes } = montar();
  const r = await correr([{ accion: 'tecla', valor: 'Enter' }], undefined, { autorizar: undefined });
  assert.match(r.resultados[0].error, /no lo aprobó/);
  assert.deepEqual(teclas(ordenes), []);
});

test('autoriza con la señal, el vencimiento, el destino y el envío; foco y apuntar reciben el dato', async () => {
  const vistas = [];
  const sitio = { ref: 'r', x: 5, y: 6, descripcion: 'botón', riesgo: 'x', destino: 'otro.test', envio: 'POST u', error: '' };
  const { correr, ordenes } = montar({ lw: { localizar: sitio, comprobar: sitio } });
  const control = new AbortController();
  await ejecutarConVence(correr, control, vistas);
  const [accion, contexto] = vistas[0];
  assert.deepEqual([accion.destino, accion.envio, accion.url], ['otro.test', 'POST u', 'http://sitio.test/']);
  assert.equal(contexto.senal, control.signal);
  const expresiones = ordenes.filter(([m]) => m === 'Runtime.evaluate').map(([, p]) => p.expression);
  assert.ok(expresiones.includes('window.__lw.foco(...["Enter"])'));
  assert.ok(expresiones.includes('window.__lw.apuntar(...["elegir","","Talla","M"])'));
});
const ejecutarConVence = (correr, control, vistas) => correr(
  [{ accion: 'clic', texto: 'Ir' }, { accion: 'tecla', valor: 'Enter' }, { accion: 'elegir', texto: 'Talla', valor: 'M' }],
  control, { autorizar: async (a, c) => vistas.push([a, c]) });

for (const [nombre, paso, extra] of [
  ['clic', { accion: 'clic', texto: 'Ir' }, { comprobar: { error: '', riesgo: 'envía un formulario con POST' } }],
  ['clic con otro envío', { accion: 'clic', texto: 'Ir' }, { comprobar: { error: '', riesgo: '', envio: 'POST http://otro/' } }],
]) {
  test(`${nombre}: si el riesgo cambió mientras se aprobaba, no se actúa`, async () => {
    const { correr, ordenes } = montar({ lw: extra });
    const r = await correr([paso]);
    assert.match(r.resultados[0].error, /cambió/);
    assert.ok(!raton(ordenes).includes('mousePressed'));
  });
}

for (const [accion, funcion, valor] of [['tecla', 'foco', 'Enter'], ['escribir', 'apuntar', 'x']]) {
  test(`${accion}: si el riesgo cambió mientras se aprobaba, no se actúa`, async () => {
    let riesgo = '';
    const { correr, ordenes, nombres } = montar({ lw: { [funcion]: () => ({ ref: 'z', descripcion: 'd', riesgo, error: '' }) } });
    const r = await correr([{ accion, texto: 'Código', valor }], undefined, { autorizar: async () => { riesgo = 'nuevo'; } });
    assert.match(r.resultados[0].error, /cambió/);
    assert.deepEqual(teclas(ordenes), []);
    assert.ok(!nombres().includes('rellenar'));
  });
}

// La página manda una petición justo al soltar el botón.
function conPeticion(metodo, url = 'http://sitio.test/api/1', veces = () => [url]) {
  return montar({
    alEnviar: (_m, p, estado) => {
      if (p?.type !== 'mouseReleased') return;
      for (const u of veces()) estado.pausada({ requestId: 'q', request: { method: metodo, url: u } });
    },
  });
}
const red = (ordenes) => ordenes.filter(([m]) => m.startsWith('Fetch.')).map(([m]) => m.slice(6));
const clicIr = [{ accion: 'clic', texto: 'Ir' }];

test('las peticiones que no son DELETE siguen sin preguntar', async () => {
  const { correr, ordenes, estado } = conPeticion('POST');
  const vistas = [];
  const r = await correr(clicIr, undefined, { autorizar: async (a) => vistas.push(a) });
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.deepEqual(red(ordenes), ['enable', 'continueRequest', 'disable']);
  assert.equal(vistas.length, 1, 'solo la del clic');
  assert.equal(estado.pausada, null);
});

test('un DELETE se bloquea antes de preguntar, nunca queda retenido', async () => {
  const { correr, ordenes } = conPeticion('DELETE', 'http://api.test/cuenta');
  const vistas = [];
  await correr(clicIr, undefined, {
    autorizar: async (a) => {
      if (a.tipo === 'peticion') assert.deepEqual(red(ordenes), ['enable', 'failRequest']);
      vistas.push(a);
    },
  });
  assert.deepEqual([vistas[1].tipo, vistas[1].envio, vistas[1].destino], ['peticion', 'DELETE http://api.test/cuenta', 'api.test']);
  assert.ok(vistas[1].riesgo);
});

test('aprobado: al repetir el paso sale una vez, y solo esa dirección', async () => {
  let urls = ['http://sitio.test/api/1'];
  const { correr, ordenes } = conPeticion('DELETE', '', () => urls);
  const preguntas = [];
  const extra = { autorizar: async (a) => { if (a.tipo === 'peticion') preguntas.push(a.envio); } };
  const una = async () => {
    ordenes.length = 0;
    const r = await correr(clicIr, undefined, extra);
    return [r.resultados[0], red(ordenes).slice(1, -1)];
  };
  let [r, hubo] = await una();
  assert.match(r.error, /repite el paso/);
  assert.deepEqual(hubo, ['failRequest']);
  urls = ['http://sitio.test/api/2'];
  [r, hubo] = await una();
  assert.deepEqual(hubo, ['failRequest'], 'otra dirección no vale');
  urls = ['http://sitio.test/api/1'];
  [r, hubo] = await una();
  assert.ok(r.ok, r.error);
  assert.deepEqual(hubo, ['continueRequest']);
  [r, hubo] = await una();
  assert.deepEqual(hubo, ['failRequest'], 'de un solo uso');
  assert.equal(preguntas.length, 3);
});

test('el permiso caduca', async () => {
  let reloj = 0;
  const { correr, ordenes } = conPeticion('DELETE');
  const extra = { ahora: () => reloj };
  await correr(clicIr, undefined, extra);
  reloj = 61_000;
  ordenes.length = 0;
  await correr(clicIr, undefined, extra);
  assert.deepEqual(red(ordenes), ['enable', 'failRequest', 'disable']);
});

test('rechazado: queda bloqueado, sin permiso, y no se pregunta dos veces por un reintento', async () => {
  const url = 'http://sitio.test/api/1';
  const { correr, ordenes, estado } = conPeticion('DELETE', url, () => [url, url]);
  let preguntas = 0;
  const r = await correr(clicIr, undefined, {
    autorizar: async (a) => {
      if (a.tipo !== 'peticion') return;
      preguntas++;
      throw new Error('la persona no lo aprobó');
    },
  });
  assert.match(r.resultados[0].error, /el clic sí se hizo.*no lo aprobó.*DELETE/);
  assert.doesNotMatch(r.resultados[0].error, /repite el paso/);
  assert.equal(preguntas, 1);
  assert.deepEqual(red(ordenes), ['enable', 'failRequest', 'failRequest', 'disable']);
  assert.ok(!estado.permisos?.size);
});

test('en un sitio sin confirmación el DELETE sale sin bloquearse', async () => {
  const { correr, ordenes } = conPeticion('DELETE');
  const r = await correr(clicIr, undefined, { exento: async () => true });
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.deepEqual(red(ordenes), ['enable', 'continueRequest', 'disable']);
});

test('si se aborta mientras se pregunta, ya estaba bloqueado y no queda permiso', async () => {
  const control = new AbortController();
  const { correr, ordenes, estado } = conPeticion('DELETE');
  const r = await correr(clicIr, control, {
    autorizar: (a) => {
      if (a.tipo !== 'peticion') return Promise.resolve();
      setImmediate(() => control.abort('se acabó'));
      return new Promise(() => {});
    },
  });
  await new Promise((s) => setTimeout(s, 5));
  assert.match(r.resultados[0].error, /se acabó/);
  assert.deepEqual(red(ordenes), ['enable', 'failRequest', 'disable']);
  assert.ok(!estado.permisos?.size);
});

for (const [caso, urls, preguntas] of [
  ['dos direcciones', ['http://sitio.test/api/1', 'http://sitio.test/api/2'], 2],
  ['la misma dos veces', ['http://sitio.test/api/1', 'http://sitio.test/api/1'], 1],
]) {
  test(`${caso}: todos los DELETE se bloquean sin esperar a que la persona conteste otro`, async () => {
    const { correr, ordenes } = conPeticion('DELETE', '', () => urls);
    const alContestar = [];
    await correr(clicIr, undefined, {
      autorizar: async (a) => {
        if (a.tipo !== 'peticion') return;
        await new Promise((s) => setTimeout(s, 10)); // la persona piensa
        alContestar.push(red(ordenes).filter((n) => n === 'failRequest').length);
      },
    });
    assert.deepEqual(alContestar, Array(preguntas).fill(2));
  });
}

const abreOtra = (url) => (_m, p, estado) => {
  if (p?.type === 'mouseReleased') (estado.ventanas ||= []).push(url);
};

test('un clic que abre otra pestaña lo dice en ese paso y no la sigue', async () => {
  const { correr, nombres } = montar({ alEnviar: abreOtra('http://otra.test/x') });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }, { accion: 'ver' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.match(r.resultados[0].salida, /el clic abrió otra pestaña.*no lo repitas.*http:\/\/otra\.test\/x/);
  assert.doesNotMatch(r.resultados[1].salida, /otra pestaña/);
  assert.ok(!nombres().includes('Page.navigate'));
});

test('sin dirección conocida, avisa igual; también si el paso falla después', async () => {
  const { correr } = montar({
    alEnviar: abreOtra('about:blank'),
    lw: { cambios: () => { throw new Error('boom'); } },
  });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.match(r.resultados[0].salida, /el clic abrió otra pestaña.*no lo repitas/);
  assert.doesNotMatch(r.resultados[0].salida, /about:blank|Dirección/);
});

const foto = (extra = {}) => montar({
  alEnviar: () => {},
  responder: {
    'Page.getLayoutMetrics': { cssVisualViewport: { pageX: 0, pageY: 100, clientWidth: 2048, clientHeight: 1000 } },
    'Page.captureScreenshot': { data: 'AAAA' },
  },
  ...extra,
});
const clip = (ordenes) => ordenes.find(([m]) => m === 'Page.captureScreenshot')[1].clip;

test('captura: lo visible, reducido a 1024 de ancho, con las claves tapadas', async () => {
  const { correr, ordenes, nombres } = foto();
  const r = await correr([{ accion: 'captura' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.equal(r.resultados[0].imagen, 'AAAA');
  assert.deepEqual(clip(ordenes), { x: 0, y: 100, width: 2048, height: 1000, scale: 0.5 });
  const n = nombres();
  assert.ok(n.indexOf('tapar') < n.indexOf('Page.captureScreenshot'));
  assert.ok(n.lastIndexOf('destapar') > n.indexOf('Page.captureScreenshot'));
});

test('captura de un elemento: usa su caja', async () => {
  const { correr, ordenes } = foto({ lw: { caja: { x: 10, y: 20, width: 100, height: 50, error: '' } } });
  const r = await correr([{ accion: 'captura', ref: 'a' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.deepEqual(clip(ordenes), { x: 10, y: 20, width: 100, height: 50, scale: 1 });
});

test('como mucho tres capturas por pedido', async () => {
  const { correr } = foto();
  const r = await correr(Array(4).fill({ accion: 'captura' }));
  assert.deepEqual(r.resultados.map((x) => x.ok), [true, true, true, false]);
});

test('el paso descargas devuelve la lista de la sesión', async () => {
  const { correr } = montar();
  const r = await correr([{ accion: 'descargas' }], new AbortController(), {
    descargas: { marcar: async () => {}, listar: async (sesion) => `lista de ${sesion}` },
  });
  assert.equal(r.resultados[0].salida, 'lista de s');
});

test('subir: pregunta con la ruta y solo entonces pone el archivo', async () => {
  const { correr, ordenes } = montar({
    lw: { apuntar: { ref: 'a1', descripcion: 'archivo «CV»', riesgo: 'sube un archivo de tu PC', error: '' } },
  });
  let pedido;
  const r = await correr([{ accion: 'subir', ref: 'a1', valor: 'C:\\s\\cv.pdf' }], new AbortController(), {
    autorizar: async (a) => { pedido = a; },
  });
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.equal(pedido.tipo, 'subir');
  assert.equal(pedido.valor, 'C:\\s\\cv.pdf');
  const puesto = ordenes.find(([m]) => m === 'DOM.setFileInputFiles')[1];
  assert.deepEqual(puesto.files, ['C:\\s\\cv.pdf']);
});

test('subir: sin aprobación no se pone nada', async () => {
  const { correr, nombres } = montar({
    lw: { apuntar: { ref: 'a1', descripcion: 'archivo «CV»', riesgo: 'sube un archivo de tu PC', error: '' } },
  });
  const r = await correr([{ accion: 'subir', ref: 'a1', valor: 'C:\\s\\cv.pdf' }], new AbortController(), {
    autorizar: async () => { throw new Error('la persona no lo aprobó'); },
  });
  assert.equal(r.resultados[0].ok, false);
  assert.ok(!nombres().includes('DOM.setFileInputFiles'));
});

test('tras un clic avisa qué POST salieron, sin bloquearlos', async () => {
  const resueltas = [];
  const { correr } = montar({
    alEnviar: (metodo, p, estado) => {
      if (p?.type === 'mouseReleased') {
        estado.pausada({ requestId: 'q', request: { method: 'POST', url: 'http://sitio.test/api/guardar?t=secreto' } });
      }
      if (metodo === 'Fetch.continueRequest' || metodo === 'Fetch.failRequest') resueltas.push(metodo);
    },
  });
  const r = await correr([{ accion: 'clic', texto: 'Ir' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.match(r.resultados[0].salida, /POST sitio\.test\/api\/guardar/);
  assert.doesNotMatch(r.resultados[0].salida, /secreto/);
  assert.deepEqual(resueltas, ['Fetch.continueRequest']);
});

test('cerrar pausa los medios y cierra la pestaña', async () => {
  const { correr, ordenes } = montar();
  const r = await correr([{ accion: 'cerrar' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  const pausa = ordenes.find(([m, p]) => m === 'Runtime.evaluate' && /pause\(\)/.test(p?.expression || ''));
  assert.ok(pausa, 'se pausan los medios');
  assert.equal(ordenes.at(-1)[0], 'cerrar', 'la pestaña se cierra al final');
});

test('cerrar cierra aunque la página no deje pausar', async () => {
  const { correr, ordenes } = montar({ url: 'about:blank' });
  const r = await correr([{ accion: 'cerrar' }]);
  assert.ok(r.resultados[0].ok, r.resultados[0].error);
  assert.match(r.resultados[0].salida, /no se pudo pausar/);
  assert.equal(ordenes.at(-1)[0], 'cerrar');
});
