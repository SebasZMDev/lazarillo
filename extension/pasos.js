// Ejecuta un lote de pasos sobre la pestaña de trabajo. No usa chrome.*: habla
// con la pestaña que le da pestanas.js. No guarda nada de las páginas.
import { conSenal, esWeb } from './util.js';

const CAMBIO = 'la página cambió mientras se pedía aprobación; no se actuó: revisa con ver antes de repetir';
const PERDIDA = 'se perdió el control de la pestaña (se canceló la depuración o se cerró); no se siguió';
const CAPTCHA = 'hay un captcha: resuélvelo en la pestaña y repite';
const ESPERA_TEXTO = 15_000;
const ESPERA_CARGA = 15_000;
const PERMISO = 60_000;                // para repetir un DELETE ya aprobado
const ASENTAR = 500;                  // tras una acción, antes de mirar cambios
const PASADA = 250;
const MAXIMO_HTML = 4_000_000;        // caracteres por paso «texto»
const MAXIMO_HTML_TOTAL = 8_000_000;  // cada avance repite lo acumulado
const MAXIMO_CAPTURAS = 3;            // por pedido: cada una cuesta tokens
const ANCHO_CAPTURA = 1024;           // píxeles

// nombre → [key, code, código de tecla de Windows, texto que escribe]
const TECLAS = {
  enter: ['Enter', 'Enter', 13, '\r'],
  tab: ['Tab', 'Tab', 9],
  escape: ['Escape', 'Escape', 27],
  backspace: ['Backspace', 'Backspace', 8],
  delete: ['Delete', 'Delete', 46],
  arrowup: ['ArrowUp', 'ArrowUp', 38],
  arrowdown: ['ArrowDown', 'ArrowDown', 40],
  arrowleft: ['ArrowLeft', 'ArrowLeft', 37],
  arrowright: ['ArrowRight', 'ArrowRight', 39],
  pageup: ['PageUp', 'PageUp', 33],
  pagedown: ['PageDown', 'PageDown', 34],
  home: ['Home', 'Home', 36],
  end: ['End', 'End', 35],
  space: [' ', 'Space', 32, ' '],
};
const ALIAS = { intro: 'enter', return: 'enter', esc: 'escape', espacio: 'space', ' ': 'space', supr: 'delete' };

function tecla(nombre) {
  const n = String(nombre).toLowerCase();
  const clave = ALIAS[n] || n;
  if (!Object.hasOwn(TECLAS, clave)) {
    const validas = Object.values(TECLAS).map(([key, code]) => (key === ' ' ? code : key));
    throw new Error(`tecla no admitida; las válidas son: ${validas.join(' ')}`);
  }
  const [key, code, vk, text] = TECLAS[clave];
  return { key, code, windowsVirtualKeyCode: vk, nativeVirtualKeyCode: vk, text };
}

// autorizar decide si se puede actuar sobre la página; si no, lanza un Error con
// el motivo. La real está en confirmacion.js; sin ella, lo riesgoso no sale.
// accion = {tipo: 'clic'|'tecla'|'escribir'|'elegir'|'peticion', ref, descripcion,
//   riesgo, destino, envio, url, tecla, valor}
async function negarRiesgo({ riesgo }) {
  if (riesgo) throw new Error('la persona no lo aprobó: no hay forma de preguntarle');
}

// Lo que se juzgó y aprobó tiene que seguir igual al actuar.
const mismoRiesgo = (a, b) => ['riesgo', 'destino', 'envio'].every((k) => (a[k] || '') === (b[k] || ''));

export async function ejecutarLote(pedido, { senal, abortar, avanzar, vence }, {
  pestanas, fuente, pausa = PASADA, asentar = ASENTAR, esperaTexto = ESPERA_TEXTO, esperaCarga = ESPERA_CARGA,
  autorizar = negarRiesgo, exento = async () => false, ahora = Date.now, descargas,
}) {
  await descargas?.marcar(pedido.sesion);
  const resultados = [];
  let htmlTotal = 0;
  let capturas = 0;
  let hecho = ''; // qué llegó ya a la página en el paso en curso
  let vigia = null; // el que vigila los DELETE del paso en curso
  const tomando = pestanas.tomar(pedido.sesion, { paraAbrir: pedido.pasos[0]?.accion === 'abrir', abortar });
  let pestana;
  try {
    pestana = await conSenal(senal, tomando);
  } catch (e) {
    // Si ganó el aborto, la pestaña puede llegar después: hay que soltarla.
    tomando.then((p) => p.soltar(), () => {});
    throw e;
  }
  const { estado } = pestana;

  const dormir = (ms) => conSenal(senal, new Promise((r) => setTimeout(r, ms)));
  const cdp = (metodo, parametros) => {
    // Tras abortar no sale ni una orden más hacia la página.
    if (senal.aborted) return Promise.reject(new Error(senal.reason));
    return conSenal(senal, pestana.enviar(metodo, parametros));
  };

  // El motivo que se muestra: si se abortó, esa es la causa.
  const causa = (e) => {
    const texto = senal.aborted ? senal.reason : e.message;
    // La orden puede fallar antes de que llegue el aviso de desconexión.
    return /detached|not attached/i.test(texto) ? PERDIDA : texto;
  };

  const marco = async () => (await cdp('Page.getFrameTree')).frameTree.frame;

  async function evaluar(expresion, contextId) {
    const r = await cdp('Runtime.evaluate', { expression: expresion, contextId, returnByValue: true });
    if (r.exceptionDetails) {
      const detalle = r.exceptionDetails.exception?.description?.split('\n')[0] || r.exceptionDetails.text;
      throw new Error(`error en la página: ${detalle}`);
    }
    return r.result.value;
  }

  // mundo devuelve el contexto aislado del documento actual, donde la página no
  // puede falsificar window.__lw. Toda llamada a la página pasa por aquí.
  async function mundo() {
    const m = await marco();
    if (m.unreachableUrl) throw new Error(`la página no cargó (${m.unreachableUrl}); usa abrir`);
    if (m.url === 'about:blank') throw new Error('la pestaña de trabajo está en blanco: usa abrir primero');
    if (!esWeb(m.url)) throw new Error('la pestaña de trabajo no está en una página http o https; no se actúa ahí');
    if (estado.mundo?.documento !== m.loaderId) {
      const { executionContextId } = await cdp('Page.createIsolatedWorld', { frameId: m.id, worldName: 'lector-web' });
      await evaluar(fuente, executionContextId);
      estado.mundo = { documento: m.loaderId, contexto: executionContextId };
    }
    return estado.mundo.contexto;
  }

  // No reintenta: si el documento cambió a mitad, repetir «rellenar» escribiría
  // en la página nueva.
  async function lw(funcion, ...argumentos) {
    const contexto = await mundo();
    try {
      return await evaluar(`window.__lw.${funcion}(...${JSON.stringify(argumentos)})`, contexto);
    } catch (e) {
      if (!senal.aborted && /context/i.test(e.message)) {
        estado.mundo = null;
        throw new Error('la página cambió mientras se actuaba; revisa con ver antes de repetir');
      }
      throw e;
    }
  }

  // esperarCarga aguarda a que termine una navegación, si la hay.
  async function esperarCarga() {
    const limite = Date.now() + esperaCarga;
    while (Date.now() < limite) {
      const m = await marco();
      if (!estado.cargando.has(m.id)) {
        if (!esWeb(m.url) || m.unreachableUrl) return true;
        try {
          if (await evaluar('document.readyState', await mundo()) === 'complete') return true;
        } catch (e) {
          if (senal.aborted) throw e;
          estado.mundo = null; // el documento está cambiando
        }
      }
      await dormir(pausa);
    }
    return false;
  }

  async function sinCaptcha() {
    if (await lw('captcha')) throw new Error(CAPTCHA);
  }

  // En los pasos de solo lectura el captcha se avisa, sin impedir leer.
  const avisoCaptcha = async (salida) => (await lw('captcha') ? `${CAPTCHA}\n${salida}`.trim() : salida);

  // vigilar mira las peticiones de la pestaña mientras dura el paso. Un DELETE
  // nunca queda retenido esperando a la persona (si se cancela la depuración,
  // Chrome lo soltaría): se bloquea y luego se pregunta. Si aprueba, queda un
  // permiso de un solo uso para esa dirección en esta pestaña, y hay que repetir.
  async function vigilar() {
    const fin = new AbortController();
    const vigente = AbortSignal.any([senal, fin.signal]);
    const permisos = (estado.permisos ||= new Map()); // url → cuándo caduca
    const preguntadas = new Set();
    const aprobadas = new Set(); // aún sin salir
    let rechazo = '';
    let cola = Promise.resolve();
    let total = 0;
    let vistos = 0;
    const enviados = new Set(); // POST, PUT y PATCH que salieron: solo se avisan
    // Sin mirar la señal: una petición pausada hay que resolverla siempre.
    const resolver = (metodo, datos) => pestana.enviar(metodo, datos).catch(() => {});
    const bloquear = (requestId) => resolver('Fetch.failRequest', { requestId, errorReason: 'BlockedByClient' });

    async function datosDe(url) {
      // info() y no marco(): la página puede estar bloqueada en esa petición.
      const pagina = (await pestana.info()).url;
      const destino = new URL(url).hostname;
      return {
        tipo: 'peticion', descripcion: '', url: pagina, envio: `DELETE ${url}`,
        destino: destino === new URL(pagina).hostname ? '' : destino,
        riesgo: 'la página quiere mandar una petición DELETE (borrar algo)',
      };
    }

    // Cada petición se resuelve nada más llegar: sale (sitio sin confirmación) o
    // se bloquea. Devuelve los datos para preguntar, o null si no hay que hacerlo.
    async function atajar(requestId, url) {
      try {
        if (vigente.aborted) throw new Error(vigente.reason);
        const datos = await conSenal(vigente, datosDe(url));
        // Sitio sin confirmación: no hay persona a la que esperar.
        if (await conSenal(vigente, exento(datos))) {
          await resolver('Fetch.continueRequest', { requestId });
          return null;
        }
        await bloquear(requestId);
        return datos;
      } catch (e) {
        rechazo ||= e.message;
        await bloquear(requestId);
        return null;
      }
    }

    // Las preguntas van de una en una; lo que preguntan ya está bloqueado.
    async function preguntar(datos, url) {
      if (!datos || preguntadas.has(url)) return; // o un reintento de la página
      preguntadas.add(url);
      try {
        if (vigente.aborted) throw new Error(vigente.reason);
        await conSenal(vigente, autorizar(datos, { senal: vigente, vence }));
        if (vigente.aborted) throw new Error(vigente.reason);
        permisos.set(url, ahora() + PERMISO);
        aprobadas.add(url);
      } catch (e) {
        rechazo ||= e.message;
      }
    }

    const atender = ({ requestId, request }) => {
      const { method, url } = request;
      if (method.toUpperCase() !== 'DELETE') {
        if (/^(POST|PUT|PATCH)$/i.test(method) && enviados.size < 5) {
          // Sin la consulta: suele llevar claves.
          const u = new URL(url);
          enviados.add(`${method.toUpperCase()} ${u.host}${u.pathname}`.slice(0, 200));
        }
        resolver('Fetch.continueRequest', { requestId });
        return;
      }
      if (!vigente.aborted && permisos.get(url) > ahora()) {
        permisos.delete(url);
        aprobadas.delete(url);
        resolver('Fetch.continueRequest', { requestId });
        return;
      }
      total++;
      const atajada = atajar(requestId, url); // ya, sin esperar a la cola
      cola = cola.then(async () => preguntar(await atajada, url));
    };

    const yo = {
      enviados: () => (enviados.size ? `la página mandó: ${[...enviados].join(', ')}` : ''),
      // Qué decir al final del paso; "" si no quedó nada bloqueado.
      aviso() {
        if (rechazo) return `${rechazo}: se bloqueó una petición DELETE de la página`;
        if (!aprobadas.size) return '';
        return 'la persona aprobó borrar, pero la petición DELETE ya se había bloqueado: ' +
          `repite el paso antes de ${PERMISO / 1000} s para que salga (una sola vez)`;
      },
      // Espera las respuestas pendientes; true si hubo alguna nueva.
      async esperar() {
        const habia = total > vistos;
        while (total > vistos) {
          vistos = total;
          await conSenal(senal, cola);
        }
        return habia;
      },
      async cerrar() {
        fin.abort('el paso terminó sin que se aprobara');
        // Primero se bloquea lo que falte (la cola lo espera): al desactivar
        // Fetch, saldría.
        const apagado = cola.then(() => resolver('Fetch.disable')).then(() => {
          if (estado.pausada === atender) estado.pausada = null;
        });
        if (!senal.aborted) await apagado;
      },
    };
    vigia = yo;
    estado.pausada = atender;
    await cdp('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] });
  }

  // despachar es el ÚNICO sitio por el que sale un clic, una tecla o un cambio
  // en un campo (que puede enviar un formulario solo).
  async function despachar(accion, comprobar, enviar) {
    await conSenal(senal, autorizar(accion, { senal, vence }));
    await vigilar();
    await comprobar(); // justo antes: la página pudo cambiar mientras se autorizaba
    await enviar();
  }

  const comprobarPunto = async (sitio) => {
    const ahora = await lw('comprobar', sitio.ref, sitio.x, sitio.y);
    if (ahora.error) throw new Error(ahora.error);
    if (!mismoRiesgo(sitio, ahora)) throw new Error(CAMBIO);
  };

  // Un botón o tecla apretados se sueltan siempre, aunque se aborte en medio.
  async function pulsarYSoltar(metodo, abajo, arriba, frase) {
    if (senal.aborted) throw new Error(senal.reason);
    hecho = frase;
    try {
      await cdp(metodo, abajo);
    } finally {
      const suelta = pestana.enviar(metodo, arriba); // sin mirar la señal
      if (senal.aborted) suelta.catch(() => {});
      else await conSenal(senal, suelta);
    }
  }

  async function clic(paso) {
    await pestana.activar();
    // Un segundo intento de localizar, siempre antes de mover el ratón.
    let sitio;
    for (let intento = 1; ; intento++) {
      try {
        sitio = await lw('localizar', paso.ref || '', paso.texto || '');
        if (sitio.error) throw new Error(sitio.error);
        await comprobarPunto(sitio);
        break;
      } catch (e) {
        if (intento === 2 || senal.aborted) throw e;
        await dormir(asentar);
      }
    }
    const { x, y } = sitio;
    const raton = (type, extra) => cdp('Input.dispatchMouseEvent', { type, x, y, ...extra });
    await despachar(
      {
        tipo: 'clic', ref: sitio.ref, descripcion: sitio.descripcion, riesgo: sitio.riesgo,
        destino: sitio.destino, envio: sitio.envio, visible: sitio.visible, url: (await marco()).url,
      },
      async () => {
        await raton('mouseMoved'); // pasar por encima puede desplegar algo que tape
        await comprobarPunto(sitio);
      },
      () => pulsarYSoltar('Input.dispatchMouseEvent',
        { type: 'mousePressed', x, y, button: 'left', buttons: 1, clickCount: 1 },
        { type: 'mouseReleased', x, y, button: 'left', buttons: 0, clickCount: 1 },
        'el clic sí se hizo'),
    );
  }

  async function pulsar(paso) {
    const { text, ...datos } = tecla(paso.valor);
    await pestana.activar();
    const mirarFoco = async () => {
      const destino = await lw('foco', datos.key);
      if (destino.error) throw new Error(destino.error);
      return destino;
    };
    const antes = await mirarFoco();
    const { ref, descripcion, riesgo, destino, envio, visible } = antes;
    const { url } = await marco();
    await despachar(
      { tipo: 'tecla', tecla: datos.key, ref, descripcion, riesgo, destino, envio, visible, url },
      async () => {
        const ahora = await mirarFoco();
        if (ahora.ref !== ref) throw new Error('el foco cambió; no se pulsó la tecla: revisa con ver');
        if (!mismoRiesgo(antes, ahora) || (await marco()).url !== url) throw new Error(CAMBIO);
      },
      () => pulsarYSoltar('Input.dispatchKeyEvent',
        { type: text ? 'keyDown' : 'rawKeyDown', ...datos, text },
        { type: 'keyUp', ...datos },
        'la tecla sí se envió'),
    );
  }

  // editar escribe o elige: primero resuelve el destino sin tocarlo, pide
  // autorización y actúa sobre esa misma referencia.
  async function editar(tipo, funcion, paso) {
    const apuntar = async (ref, texto) => {
      const opcion = tipo === 'elegir' ? [paso.valor || ''] : [];
      const destino = await lw('apuntar', tipo, ref, texto, ...opcion);
      if (destino.error) throw new Error(destino.error);
      return destino;
    };
    const antes = await apuntar(paso.ref || '', paso.texto || '');
    const { ref, descripcion, riesgo, destino, envio } = antes;
    // La persona ve lo que se va a poner, salvo en una contraseña.
    const valor = descripcion.startsWith('contraseña') ? '' : String(paso.valor || '').slice(0, 300);
    await despachar(
      { tipo, ref, descripcion, riesgo, destino, envio, valor, url: (await marco()).url },
      async () => {
        if (!mismoRiesgo(antes, await apuntar(ref, ''))) throw new Error(CAMBIO);
      },
      async () => {
        hecho = `se intentó ${tipo} (puede haber quedado hecho)`;
        const { error } = await lw(funcion, ref, '', paso.valor || '');
        if (error) {
          hecho = '';
          throw new Error(error);
        }
        hecho = `${tipo} sí se hizo`;
      },
    );
  }

  // subir pone en un campo de archivo uno que el servidor ya comprobó.
  async function subir(paso) {
    const apuntar = async (ref, texto) => {
      const destino = await lw('apuntar', 'subir', ref, texto);
      if (destino.error) throw new Error(destino.error);
      return destino;
    };
    const antes = await apuntar(paso.ref || '', paso.texto || '');
    const { ref, descripcion, riesgo, destino, envio } = antes;
    await despachar(
      { tipo: 'subir', ref, descripcion, riesgo, destino, envio, valor: paso.valor, url: (await marco()).url },
      async () => {
        if (!mismoRiesgo(antes, await apuntar(ref, ''))) throw new Error(CAMBIO);
      },
      async () => {
        const { result } = await cdp('Runtime.evaluate', {
          expression: `window.__lw.nodo(${JSON.stringify(ref)})`, contextId: await mundo(), returnByValue: false,
        });
        hecho = 'se intentó subir (puede haber quedado hecho)';
        try {
          await cdp('DOM.setFileInputFiles', { files: [paso.valor], objectId: result.objectId });
        } catch (e) {
          if (!/not allowed/i.test(e.message)) throw e;
          hecho = '';
          throw new Error('Chrome no deja poner archivos: en chrome://extensions → Lazarillo → Detalles, activa «Permitir acceso a URL de archivo»');
        }
        hecho = 'subir sí se hizo';
      },
    );
  }

  // actuar envuelve una acción y cuenta qué cambió en la página.
  async function actuar(accion) {
    await sinCaptcha();
    const antes = await lw('foto');
    vigia = null;
    try {
      let salida;
      let cargo;
      try {
        await accion();
        do {
          await dormir(asentar);
          cargo = await esperarCarga();
        } while (await vigia.esperar());
        try {
          salida = await avisoCaptcha(await lw('cambios', antes));
        } catch (e) {
          if (senal.aborted) throw e;
          salida = `hecho, pero no se pudo mirar el resultado: ${causa(e)}`;
        }
        await vigia.esperar();
      } finally {
        await vigia?.cerrar();
      }
      const aviso = vigia.aviso();
      if (aviso) throw new Error(aviso);
      const mandado = vigia.enviados();
      if (mandado) salida = `${salida}\n${mandado}`;
      return cargo ? salida : `${salida}\n(la página seguía cargando)`;
    } catch (e) {
      if (!hecho) throw e;
      // Que no parezca que no pasó nada: repetirlo podría duplicar la acción.
      throw Object.assign(new Error(`${hecho}, pero después falló: ${causa(e)}`), { explicado: true });
    }
  }

  const ACCIONES = {
    async abrir(paso) {
      if (!esWeb(paso.url)) throw new Error('solo se abren direcciones http:// o https://');
      await pestana.activar();
      estado.mundo = null;
      const r = await cdp('Page.navigate', { url: paso.url });
      if (r.errorText) throw new Error(`no se pudo abrir: ${r.errorText}`);
      const cargo = await esperarCarga();
      const { url } = await marco();
      if (!esWeb(url)) throw new Error('la navegación terminó fuera de http/https; no se actúa ahí');
      return { salida: await avisoCaptcha(cargo ? '' : '(la página seguía cargando)') };
    },
    async ver() {
      return { salida: await avisoCaptcha(await lw('ver')) };
    },
    async texto() {
      const html = (await lw('html')).slice(0, MAXIMO_HTML);
      htmlTotal += html.length;
      if (htmlTotal > MAXIMO_HTML_TOTAL) {
        throw new Error('demasiado texto en un solo pedido; pide «texto» en un pedido aparte');
      }
      return { html, url: (await marco()).url, salida: await avisoCaptcha('') };
    },
    async captura(paso) {
      if (++capturas > MAXIMO_CAPTURAS) {
        throw new Error(`como mucho ${MAXIMO_CAPTURAS} capturas por pedido; pide las demás aparte`);
      }
      await pestana.activar(); // una pestaña de fondo no se dibuja
      let zona;
      if (paso.ref) {
        zona = await lw('caja', paso.ref);
        if (zona.error) throw new Error(zona.error);
      } else {
        const { cssVisualViewport: v } = await cdp('Page.getLayoutMetrics');
        zona = { x: v.pageX, y: v.pageY, width: v.clientWidth, height: v.clientHeight };
      }
      const { x, y, width, height } = zona;
      const densidad = await evaluar('devicePixelRatio', await mundo());
      const scale = Math.min(1, ANCHO_CAPTURA / (width * densidad));
      const marcos = await lw('tapar');
      let data;
      try {
        ({ data } = await cdp('Page.captureScreenshot', {
          format: 'jpeg', quality: 60, captureBeyondViewport: true, clip: { x, y, width, height, scale },
        }));
      } finally {
        await lw('destapar').catch(() => {});
      }
      const nota = marcos > 0 ? '(los marcos incrustados salen en blanco: podrían tener datos que no se pueden tapar)' : '';
      return { imagen: data, salida: await avisoCaptcha(nota) };
    },
    async descargas() {
      return { salida: await descargas.listar(pedido.sesion) };
    },
    async buscar(paso) {
      return { salida: await avisoCaptcha(await lw('buscar', paso.texto)) };
    },
    async clic(paso) {
      return { salida: await actuar(() => clic(paso)) };
    },
    async escribir(paso) {
      return { salida: await actuar(() => editar('escribir', 'rellenar', paso)) };
    },
    async elegir(paso) {
      return { salida: await actuar(() => editar('elegir', 'elegir', paso)) };
    },
    async subir(paso) {
      return { salida: await actuar(() => subir(paso)) };
    },
    async tecla(paso) {
      return { salida: await actuar(() => pulsar(paso)) };
    },
    // Pausa y silencia el audio y el video, y cierra la pestaña de trabajo (la
    // siguiente acción abrirá otra). Sin esto, un video queda sonando.
    async cerrar() {
      let nota = '';
      try {
        await evaluar(
          "document.querySelectorAll('video,audio').forEach((m) => { m.pause(); m.muted = true; })",
          await mundo(),
        );
      } catch (e) {
        if (senal.aborted) throw e;
        nota = 'no se pudo pausar el audio; se cierra la pestaña igual';
      }
      await pestana.cerrar();
      return { salida: nota };
    },
    async esperar(paso) {
      const limite = Date.now() + esperaTexto;
      for (;;) {
        try {
          const hallado = await lw('buscar', paso.texto);
          if (hallado !== 'sin coincidencias') return { salida: hallado };
        } catch (e) {
          if (senal.aborted || Date.now() >= limite) throw e;
          estado.mundo = null; // puede estar navegando
        }
        if (Date.now() >= limite) {
          await sinCaptcha();
          throw new Error(`el texto no apareció en ${Math.round(esperaTexto / 1000)} s`);
        }
        await dormir(pausa);
      }
    },
  };

  // Un diálogo se cancela solo; salvo en un simple aviso, el paso no logró lo
  // que quería y no se sigue.
  function contarDialogos(resultado) {
    const dialogos = estado.dialogos.splice(0);
    if (!dialogos.length) return;
    const nota = dialogos
      .map((d) => `la página abrió un diálogo ${d.tipo} y se canceló: «${String(d.mensaje).slice(0, 200)}»`)
      .join('\n');
    resultado.salida = [resultado.salida, nota].filter(Boolean).join('\n');
    if (resultado.ok && dialogos.some((d) => d.tipo !== 'alert')) {
      resultado.ok = false;
      resultado.error = 'no se aceptan diálogos: si hace falta aceptarlo, hazlo tú en la pestaña';
    }
  }

  // La pestaña nueva no se sigue; sin este aviso parecería que no pasó nada y
  // se repetiría la acción. La dirección es de la página: va solo en la salida.
  function contarVentanas(resultado) {
    const abiertas = estado.ventanas?.splice(0) || [];
    if (!abiertas.length) return;
    let nota = hecho.startsWith('el clic')
      ? 'el clic abrió otra pestaña, que no se sigue: ya se hizo, no lo repitas'
      : 'se abrió otra pestaña, que no se sigue: no repitas la acción que la abrió';
    const direcciones = abiertas.filter(esWeb).map((u) => u.slice(0, 500));
    if (direcciones.length) nota += `. Dirección: ${direcciones.join(' ')}`;
    resultado.salida = [resultado.salida, nota].filter(Boolean).join('\n');
  }

  // Dirección y título para la cabecera; si la pestaña ya no está, nada.
  async function donde() {
    try {
      const { url, title } = await pestana.info();
      return { url, titulo: title };
    } catch {
      return {};
    }
  }

  try {
    for (const paso of pedido.pasos) {
      const resultado = { accion: paso.accion, ok: true };
      hecho = '';
      try {
        if (senal.aborted) throw new Error(senal.reason);
        if (!Object.hasOwn(ACCIONES, paso.accion)) throw new Error(`acción desconocida: ${paso.accion}`);
        Object.assign(resultado, await ACCIONES[paso.accion](paso));
      } catch (e) {
        resultado.ok = false;
        resultado.error = e.explicado ? e.message : causa(e);
      }
      contarDialogos(resultado);
      contarVentanas(resultado);
      resultados.push(resultado);
      avanzar({ ...(await donde()), resultados: [...resultados] });
      if (!resultado.ok) break;
    }
    return { ...(await donde()), resultados };
  } finally {
    pestana.soltar();
  }
}
