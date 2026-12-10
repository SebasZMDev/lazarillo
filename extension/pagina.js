// Lógica que vive dentro de la página. La extensión evalúa este archivo con
// chrome.debugger (Runtime.evaluate) y luego llama a window.__lw.*.
// Todo lo que devuelve se puede pasar a JSON. El valor de un campo de
// contraseña no sale por ninguna función.
(() => {
  // Reinyectar no debe borrar las referencias vivas.
  if (window.__lw) return;

  const MAX_LINEAS = 150;      // ver
  const MAX_NOMBRE = 120;      // caracteres por nombre
  const MAX_COINCIDENCIAS = 10;
  const MAX_FRAGMENTO = 200;
  const MAX_FOTO = 2000;       // líneas que recuerda foto
  const VIEJA = 'referencia vieja, usa ver';

  const USABLES = 'a[href], area[href], button, input:not([type=hidden]), select, textarea, summary, ' +
    '[contenteditable=""], [contenteditable=true], [contenteditable=plaintext-only], [onclick], ' +
    ['button', 'link', 'checkbox', 'radio', 'tab', 'menuitem', 'option', 'switch', 'combobox', 'textbox', 'searchbox']
      .map((r) => `[role=${r}]`).join(', ');
  const SECRETOS = 'input[type=password i], input[autocomplete*=password i]';

  // --- referencias ---
  // La marca distingue un documento de otro: sin ella, tras navegar «e1» sería
  // otro elemento. Reinyectar no pasa por aquí, así que se conserva.
  const marca = Array.from(crypto.getRandomValues(new Uint8Array(4)), (n) => (n % 36).toString(36)).join('');
  const porRef = new Map();       // "k3f9-e1" → {el, firma}
  const refDeElemento = new WeakMap();
  let contador = 0;
  // Se recuerdan: un botón «mostrar contraseña» cambia el tipo del campo.
  const secretos = new WeakSet();
  const marcarSecretos = () => document.querySelectorAll(SECRETOS).forEach((e) => secretos.add(e));
  marcarSecretos();
  document.addEventListener('input', (e) => {
    if (e.target.matches && e.target.matches(SECRETOS)) secretos.add(e.target);
  }, true);

  // --- texto ---
  // Los nombres vienen de la página: se dejan en una sola línea y sin «».
  const limpiar = (s) => String(s ?? '').replace(/[\s\u0000-\u001f\u007f-\u009f]+/g, ' ').replace(/[«»]/g, '"').trim();
  // Array.from corta por caracteres completos y no parte un emoji.
  const recortar = (s, n) => {
    const c = Array.from(s);
    return c.length > n ? c.slice(0, n).join('') + '…' : s;
  };
  // Para comparar sin mayúsculas ni tildes; la virgulilla de la ñ se conserva.
  const plano = (s) => limpiar(s).normalize('NFD')
    .replace(/(?!(?<=[nN])\u0303)[\u0300-\u036f]/g, '').normalize('NFC').toLowerCase();

  // El texto de una etiqueta sin el de los controles que envuelve.
  function textoEtiqueta(etiqueta) {
    let s = '';
    for (const n of etiqueta.childNodes) {
      if (n.nodeType === Node.TEXT_NODE) s += n.textContent;
      else if (n.nodeType === Node.ELEMENT_NODE && !n.matches('input, select, textarea, [contenteditable], script, style')) {
        s += ' ' + textoEtiqueta(n);
      }
    }
    return s;
  }

  const esBotonInput = (el) => el.tagName === 'INPUT' && ['button', 'submit', 'reset', 'image'].includes(el.type);
  const esEditable = (el) => el.isContentEditable ||
    el.tagName === 'TEXTAREA' ||
    (el.tagName === 'INPUT' && !esBotonInput(el) && !['checkbox', 'radio', 'file', 'range', 'color'].includes(el.type));

  // El editor en sí; lo que lleva dentro (botones, enlaces) se juzga aparte.
  const anfitrion = (el) => el.isContentEditable && !el.parentElement?.isContentEditable;
  // Donde se teclea texto: pulsar ahí solo pone el cursor.
  const esTexto = (el) => anfitrion(el) || el.tagName === 'TEXTAREA' ||
    (el.tagName === 'INPUT' && esEditable(el));

  // Lo que la persona ve en el control, que puede no ser su nombre accesible.
  function textoVisible(el) {
    if (esBotonInput(el)) return limpiar(el.value || el.alt);
    if (el.matches('input[type=checkbox], input[type=radio]')) {
      return limpiar(Array.from(el.labels || [], textoEtiqueta).join(' '));
    }
    if (esTexto(el) || el.tagName === 'INPUT' || el.tagName === 'SELECT') return '';
    return limpiar(el.innerText || '');
  }
  // Para la ventana de confirmación: solo cuando difiere del nombre.
  const aLaVista = (el) => {
    const t = textoVisible(el);
    return t === nombreCompleto(el) ? '' : recortar(t, MAX_FRAGMENTO);
  };

  // El nombre entero sirve para comparar; el recortado, solo para mostrar.
  function nombreCompleto(el) {
    const candidatos = [
      () => (el.getAttribute('aria-labelledby') || '').split(/\s+/)
        .map((id) => id && document.getElementById(id)).filter(Boolean).map(textoEtiqueta).join(' '),
      () => el.getAttribute('aria-label'),
      () => Array.from(el.labels || [], textoEtiqueta).join(' '),
      // El valor solo es nombre en los botones; en un campo es lo escrito.
      () => esBotonInput(el) && (el.value || el.alt || { submit: 'Enviar', reset: 'Restablecer' }[el.type]),
      // Lo escrito en un campo editable tampoco es su nombre.
      () => !anfitrion(el) && !['INPUT', 'SELECT', 'TEXTAREA'].includes(el.tagName) && (el.innerText || el.textContent),
      () => el.querySelector('img[alt]')?.alt,
      () => el.getAttribute('title'),
      () => el.getAttribute('placeholder'),
      () => el.getAttribute('name'),
    ];
    for (const c of candidatos) {
      const s = limpiar(c() || '');
      if (s) return s;
    }
    return '';
  }

  function tipo(el) {
    const rol = el.getAttribute('role');
    const porRol = {
      button: 'botón', link: 'enlace', checkbox: 'casilla', radio: 'opción', tab: 'pestaña', menuitem: 'menú',
      option: 'opción', switch: 'casilla', combobox: 'lista', textbox: 'campo', searchbox: 'campo',
    }[rol];
    if (secretos.has(el) || el.matches(SECRETOS)) return 'contraseña';
    if (porRol) return porRol;
    if (el.tagName === 'A' || el.tagName === 'AREA') return 'enlace';
    if (el.tagName === 'BUTTON' || el.tagName === 'SUMMARY' || esBotonInput(el)) return 'botón';
    if (el.tagName === 'SELECT') return 'lista';
    if (el.type === 'checkbox') return 'casilla';
    if (el.type === 'radio') return 'opción';
    if (el.type === 'file') return 'archivo';
    if (esEditable(el)) return 'campo';
    return 'elemento';
  }

  const descripcion = (el) => `${tipo(el)} «${recortar(nombreCompleto(el), MAX_NOMBRE)}»`;

  // La firma detecta un nodo que la página reutilizó para otra cosa: cambia con
  // la dirección, el destino del enlace o el texto de su fila o tarjeta.
  function firma(el) {
    const fila = el.closest('li, tr, article');
    return JSON.stringify([location.href, tipo(el), nombreCompleto(el), textoVisible(el), el.getAttribute('href'),
      fila ? limpiar(textoEtiqueta(fila)) : '']);
  }

  function referencia(el) {
    const actual = firma(el);
    let ref = refDeElemento.get(el);
    // Si cambió, recibe una nueva: la anterior no debe revivir con otro sentido.
    if (porRef.get(ref)?.firma !== actual) {
      porRef.delete(ref);
      ref = `${marca}-e${++contador}`;
      refDeElemento.set(el, ref);
      porRef.set(ref, { el, firma: actual });
    }
    return ref;
  }

  // --- estado de un elemento ---
  function visible(el) {
    if (!el.checkVisibility({ visibilityProperty: true, opacityProperty: true })) return false;
    const r = el.getBoundingClientRect();
    // Lo colocado antes del inicio de la página no se alcanza ni desplazando.
    return r.width > 0 && r.height > 0 && r.right + scrollX > 0 && r.bottom + scrollY > 0;
  }
  const deshabilitado = (el) => el.matches(':disabled') || !!el.closest('[aria-disabled=true], [inert]');
  const usables = () => Array.from(document.querySelectorAll(USABLES));

  // resolver devuelve {el} o {error}. Con texto solo actúa sobre una
  // coincidencia exacta y única.
  function resolver(ref, texto, sirve = () => true) {
    marcarSecretos();
    let el;
    if (ref) {
      const dato = porRef.get(ref);
      if (!dato || !dato.el.isConnected || firma(dato.el) !== dato.firma) return { error: VIEJA };
      el = dato.el;
      if (!sirve(el)) return { error: `${descripcion(el)} no admite esa acción` };
    } else {
      const buscado = plano(texto);
      if (!buscado) return { error: 'falta ref o texto' };
      const dicho = `«${recortar(limpiar(texto), MAX_NOMBRE)}»`;
      const parciales = usables().filter((e) => sirve(e) && plano(nombreCompleto(e)).includes(buscado));
      // Exacto o parcial se decide entre todos, antes de mirar cuáles sirven:
      // un «Enviar» deshabilitado no debe caer en «Enviar y borrar».
      const exactos = parciales.filter((e) => plano(nombreCompleto(e)) === buscado);
      const candidatos = exactos.length ? exactos : parciales;
      if (!candidatos.length) return { error: `no encontré ${dicho}; usa ver` };
      const listos = candidatos.filter((e) => visible(e) && !deshabilitado(e));
      if (listos.length > 1 || (listos.length && !exactos.length)) {
        const lista = listos.slice(0, MAX_COINCIDENCIAS).map((e) => `${referencia(e)} ${descripcion(e)}`);
        const resto = listos.length - lista.length;
        const motivo = exactos.length ? 'coincide con varios' : 'no coincide exactamente con ninguno';
        return { error: `${dicho} ${motivo}, usa ref: ${lista.join(', ')}${resto > 0 ? ` y ${resto} más` : ''}` };
      }
      // Sin ninguno utilizable, se toma uno para explicar por qué.
      el = listos[0] || candidatos.find(visible) || candidatos[0];
    }
    if (!visible(el)) return { error: `${descripcion(el)} está oculto` };
    if (deshabilitado(el)) return { error: `${descripcion(el)} está deshabilitado` };
    return { el };
  }

  // golpea dice por qué un clic en (x, y) no caería en el elemento; "" si cae.
  function golpea(el, x, y) {
    const encima = document.elementFromPoint(x, y);
    if (!encima) return `${descripcion(el)} está oculto (queda fuera de la pantalla)`;
    const control = encima.closest(USABLES);
    const etiqueta = encima.closest('label');
    let otro = null;
    if (el.contains(encima)) {
      // Dentro del elemento puede haber otro control, o la etiqueta de uno.
      if (control !== el) otro = control;
      else if (etiqueta && etiqueta !== el && el.contains(etiqueta) && etiqueta.control && etiqueta.control !== el) {
        otro = etiqueta.control;
      }
    } else if (etiqueta?.control === el) {
      // La etiqueta propia vale, salvo que ahí haya, p. ej., un enlace.
      if (control && control !== el && etiqueta.contains(control)) otro = control;
    } else {
      const quien = recortar(limpiar(encima.innerText || encima.tagName.toLowerCase()), 60);
      return `${descripcion(el)} está tapado por otro elemento («${quien}»)`;
    }
    return otro ? `en ese punto de ${descripcion(el)} hay otro control (${descripcion(otro)})` : '';
  }

  // --- riesgo ---
  // Decide si la persona tiene que aprobar la acción. Ante la duda, pregunta.
  // Los motivos son texto propio: de la página solo entra el nombre de un host.
  // Palabras enteras, sin tildes (plano conserva la ñ). Las españolas pueden
  // llevar pronombre pegado: «bórralo», «enviarle».
  const ESPANOLAS = [
    'paga', 'pagar', 'pague', 'compra', 'comprar', 'compre', 'elimina', 'eliminar', 'elimine',
    'envia', 'enviar', 'envie', 'borra', 'borrar', 'borre', 'confirma', 'confirmar', 'confirme',
    'publica', 'publicar', 'publique', 'transfiere', 'transferir', 'transfiera',
  ].join('|');
  const OTRAS = ['cancel(?:a|ar|e) (?:(?:la|tu|mi|su) )?suscripcion',
    'pay', 'buy', 'order', 'send', 'submit', 'delete', 'remove',
    'pedido', 'purchase', 'confirm', 'check[ -]?out', 'publish', 'transfer'].join('|');
  const PALABRAS = new RegExp(
    `(?<![\\p{L}\\p{N}])((?:${ESPANOLAS})(?:me|te|se|nos)?(?:lo|la|los|las|le|les)?|${OTRAS})(?![\\p{L}\\p{N}])`, 'u');
  // Manejadores escritos en el HTML. Los puestos con addEventListener no se ven.
  const ENVIA = /submit|delete|\.send\(|sendbeacon|method\s*:\s*['"`](post|put|patch)/i;
  const AL_PULSAR = ['onclick', 'onmousedown', 'onmouseup', 'onpointerdown', 'onpointerup', 'onkeydown', 'onkeyup', 'onkeypress'];
  const AL_CAMBIAR = ['onchange', 'oninput', 'onblur', 'onfocusout'];

  // El método, no una propiedad: un <input name="getAttribute"> no puede taparlo.
  const atributo = (el, n) => Element.prototype.getAttribute.call(el, n);
  const formDe = (el) => el.form || el.closest('form');
  const esEnvio = (el) => (el.tagName === 'BUTTON' || el.tagName === 'INPUT') && ['submit', 'image'].includes(el.type);
  const metodoDe = (form, boton) =>
    ((boton && atributo(boton, 'formmethod')) ?? atributo(form, 'method') ?? '').trim().toLowerCase() || 'get';

  // Un «Comprar» a secas fuera del carrito y del pago solo mete al carrito. Los
  // demás motivos (formulario POST, código que envía) siguen preguntando.
  const PAGANDO = /cart|carr?o|checkout|pago|payment|pedido|order/i;
  const alCarrito = (el) => plano(textoVisible(el)).trim() === 'comprar' &&
    plano(nombreCompleto(el)).trim() === 'comprar' && !PAGANDO.test(location.pathname);

  function palabras(el, motivos, extra = []) {
    const textos = [nombreCompleto(el), atributo(el, 'aria-label'), atributo(el, 'title'), atributo(el, 'alt'),
      textoVisible(el),
      esTexto(el) || el.tagName === 'SELECT' ? '' : el.textContent,
      ...Array.from(el.querySelectorAll('img[alt], svg title'), (e) => atributo(e, 'alt') || e.textContent),
      ...extra];
    // Un guion suave, un ancho cero o un selector de variante no deben esconderla.
    const hallada = textos
      .map((t) => PALABRAS.exec(plano(String(t || '').replace(/[\p{Cf}\p{Default_Ignorable_Code_Point}]/gu, '')))?.[1])
      .find(Boolean);
    if (hallada && !alCarrito(el)) motivos.add(`menciona «${hallada}»`);
  }

  // A dónde va algo, si es fuera del sitio actual.
  function fuera(direccion) {
    try {
      const u = new URL(direccion || location.href, document.baseURI);
      return { url: u.href, destino: u.hostname === location.hostname ? '' : u.hostname || u.protocol };
    } catch {
      return { url: '(dirección ilegible)', destino: '(desconocido)' };
    }
  }

  function envio(form, boton, j) {
    const metodo = metodoDe(form, boton);
    const accion = (boton && atributo(boton, 'formaction')) ?? atributo(form, 'action');
    const { url, destino } = fuera(accion);
    const nombre = ['get', 'post', 'put', 'patch', 'delete', 'dialog'].includes(metodo) ? metodo.toUpperCase() : 'POST';
    // Entera: se compara al volver a mirar; la ventana ya la recorta.
    // Un GET sin destino suele manejarlo el código: no se presenta como seguro.
    j.envio = accion === null && metodo === 'get' ? 'no se sabe qué petición saldrá' : `${nombre} ${url}`;
    if (metodo !== 'get') j.motivos.add(`envía un formulario con ${nombre}`);
    if (destino) {
      j.destino = destino;
      j.motivos.add('el formulario envía a otro sitio');
    }
  }

  // Cuando el envío lo haría el código de la página, no se sabe por qué botón:
  // se miran la acción de esos formularios y todos sus formaction.
  function destinos(forms, j) {
    for (const form of forms) {
      const botones = Array.from(form.getRootNode().querySelectorAll('button, input')).filter((b) => b.form === form);
      for (const direccion of [atributo(form, 'action'), ...botones.map((b) => atributo(b, 'formaction'))]) {
        if (direccion === null) continue;
        const { url, destino } = fuera(direccion);
        if (!destino) continue;
        j.destino = destino;
        j.envio ||= `${metodoDe(form).toUpperCase()} ${url}`;
        return;
      }
    }
  }

  function manejadores(el, nombres, motivos) {
    for (let e = el; e; e = e.parentElement) {
      if (nombres.some((n) => ENVIA.test(atributo(e, n) || ''))) motivos.add('su código parece enviar o borrar algo');
    }
  }

  // Lo que provoca pulsar el elemento (clic, o Enter y Espacio sobre él).
  function alActivar(el, j) {
    manejadores(el, AL_PULSAR, j.motivos);
    const control = el.closest('button, input, a[href], area[href]') || el.closest('label')?.control || el;
    if (control.matches('input[type=checkbox], input[type=radio]')) alCambiar(control, j);
    // Poner el cursor en un campo no actúa.
    if (esTexto(control) || control.tagName === 'SELECT') return;
    palabras(el, j.motivos, control === el ? [] : [nombreCompleto(control)]);
    const form = formDe(control);
    if (control.tagName === 'A' || control.tagName === 'AREA') {
      const href = atributo(control, 'href') || '';
      j.destino = fuera(href).destino;
      if (!/^(#|javascript:)/i.test(href.trim())) return;
    }
    // Un botón sin formulario es de tipo submit, pero no envía por sí solo.
    if (esEnvio(control) && form) {
      envio(form, control, j);
      return;
    }
    // Un botón de mentira, o type=button, puede enviar el formulario por código.
    const falsoBoton = control.matches('button:not([type=reset]), input[type=button], a[href], [role=button], [onclick]');
    if (falsoBoton && form && metodoDe(form) !== 'get') j.motivos.add('puede enviar un formulario que no es GET');
    if (j.motivos.size) destinos(form ? [form] : Array.from(document.forms), j);
  }

  // Lo que provoca cambiar el valor de un campo.
  function alCambiar(el, j, accion) {
    const form = formDe(el);
    const codigo = [el, form].filter(Boolean).flatMap((e) => AL_CAMBIAR.map((n) => atributo(e, n))).filter(Boolean);
    if (codigo.some((c) => ENVIA.test(c))) j.motivos.add('su código parece enviar o borrar algo');
    if (form && metodoDe(form) !== 'get' && (codigo.length || accion === 'elegir')) {
      j.motivos.add('al cambiarlo se puede enviar un formulario que no es GET');
    }
    if (j.motivos.size) destinos(form ? [form] : Array.from(document.forms), j);
  }

  function alTeclear(el, tecla, j) {
    const escribe = el && (esTexto(el) || atributo(el, 'role') === 'textbox');
    if (tecla === 'Delete' || tecla === 'Backspace') {
      if (!escribe) j.motivos.add(`${tecla} fuera de un campo de texto puede borrar algo`);
    } else if (!el) {
      if (tecla === 'Enter') j.motivos.add('Enter sin ningún elemento con foco: no se sabe qué hará');
    } else if (tecla === 'Enter') {
      const largo = el.tagName !== 'INPUT' && escribe;
      const campo = !largo && (el.tagName === 'SELECT' || (el.tagName === 'INPUT' && !esBotonInput(el)));
      if (!largo && !campo) return alActivar(el, j);
      manejadores(el, AL_PULSAR, j.motivos);
      if (largo) j.motivos.add('Enter aquí puede enviar el mensaje');
      const form = formDe(el);
      if (form) {
        // Enter en un campo equivale a pulsar el primer botón de envío.
        const boton = Array.from(el.getRootNode().querySelectorAll('button, input'))
          .find((b) => b.form === form && esEnvio(b));
        if (boton) palabras(boton, j.motivos);
        envio(form, boton, j);
      } else if (campo && !el.matches('[type=search], [role=searchbox], [role=combobox]')) {
        j.motivos.add('Enter en un campo sin formulario puede enviar algo');
      }
    } else if (tecla === ' ') {
      if (!escribe) alActivar(el, j);
    } else if (/^(Arrow|Page|Home|End)/.test(tecla) && el.matches('select, input[type=radio]')) {
      alCambiar(el, j, 'elegir');
    }
  }

  // juzgar devuelve {riesgo, destino, envio}: el motivo ("" si no hay), el host
  // al que iría si es otro, y el método y dirección del formulario.
  function juzgar(analizar) {
    const j = { motivos: new Set(), destino: '', envio: '' };
    analizar(j);
    return { riesgo: Array.from(j.motivos).join('; '), destino: j.destino, envio: j.envio };
  }

  // --- API ---
  function ver() {
    marcarSecretos();
    for (const [ref, dato] of porRef) if (!dato.el.isConnected) porRef.delete(ref);
    const lista = usables().filter((e) => visible(e) && !deshabilitado(e));
    const lineas = lista.slice(0, MAX_LINEAS).map((e) => `${referencia(e)} ${descripcion(e)}`);
    if (lista.length > MAX_LINEAS) {
      lineas.push(`(${lista.length - MAX_LINEAS} elementos más sin listar; usa buscar, o actúa por su texto visible)`);
    }
    return lineas.join('\n') || '(no hay elementos usables)';
  }

  const lineasVisibles = () => (document.body?.innerText || '').split('\n').map(limpiar).filter(Boolean);

  function buscar(texto) {
    const buscado = plano(texto);
    const halladas = buscado ? lineasVisibles().filter((l) => plano(l).includes(buscado)) : [];
    if (!halladas.length) return 'sin coincidencias';
    const salida = halladas.slice(0, MAX_COINCIDENCIAS).map((l) => {
      // El fragmento se centra en la coincidencia (posición aproximada si hay tildes).
      const letras = Array.from(l);
      const desde = Math.max(0, Array.from(plano(l).split(buscado)[0]).length - MAX_FRAGMENTO / 2);
      return (desde > 0 ? '…' : '') + recortar(letras.slice(desde).join(''), MAX_FRAGMENTO);
    });
    if (halladas.length > MAX_COINCIDENCIAS) salida.push(`(${halladas.length - MAX_COINCIDENCIAS} coincidencias más)`);
    return salida.join('\n');
  }

  function html() {
    if (!document.body) return '';
    marcarSecretos();
    // La copia va a un documento inerte: no carga imágenes ni ejecuta nada,
    // y quitarle valores no toca la página real.
    const copia = document.implementation.createHTMLDocument('').importNode(document.body, true);
    const originales = document.body.querySelectorAll('input');
    const copias = copia.querySelectorAll('input');
    originales.forEach((e, i) => {
      if (secretos.has(e)) copias[i].removeAttribute('value');
    });
    // El contenido de template y noscript no lo recorre querySelectorAll.
    copia.querySelectorAll('template, noscript').forEach((e) => e.remove());
    copia.querySelectorAll(SECRETOS).forEach((e) => e.removeAttribute('value'));
    return copia.outerHTML;
  }

  function localizar(ref, texto) {
    const salida = { ref: '', x: 0, y: 0, descripcion: '', riesgo: '', error: '' };
    const { el, error } = resolver(ref, texto);
    if (error) return { ...salida, error };
    salida.descripcion = descripcion(el);
    el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
    // Un enlace partido en dos líneas tiene varios rectángulos: se usa el primero.
    const r = el.getClientRects()[0] || el.getBoundingClientRect();
    const x = (Math.max(r.left, 0) + Math.min(r.right, innerWidth)) / 2;
    const y = (Math.max(r.top, 0) + Math.min(r.bottom, innerHeight)) / 2;
    const fallo = golpea(el, x, y);
    if (fallo) return { ...salida, error: fallo };
    return { ...salida, ref: referencia(el), x, y, visible: aLaVista(el), ...juzgar((j) => alActivar(el, j)) };
  }

  // Se llama justo antes del clic: la página pudo cambiar desde localizar.
  function comprobar(ref, x, y) {
    if (!ref) return { error: VIEJA };
    const { el, error } = resolver(ref, '');
    if (error) return { error };
    return { error: golpea(el, x, y), ...juzgar((j) => alActivar(el, j)) };
  }

  // Qué admite cada acción que escribe en un campo.
  const SIRVE = { escribir: esEditable, elegir: (e) => e.tagName === 'SELECT', subir: (e) => e.matches('input[type=file]') };

  // apuntar resuelve el destino de escribir o elegir sin tocar la página, para
  // poder pedir autorización antes de actuar sobre esa misma referencia.
  function apuntar(accion, ref, texto, valor) {
    const salida = { ref: '', descripcion: '', riesgo: '', error: '' };
    const { el, error } = resolver(ref, texto, SIRVE[accion]);
    if (error) return { ...salida, error };
    const juicio = juzgar((j) => {
      alCambiar(el, j, accion);
      if (accion === 'subir') {
        // Siempre se pregunta: saca un archivo de la PC.
        j.motivos.add('sube un archivo de tu PC');
        const form = formDe(el);
        destinos(form ? [form] : Array.from(document.forms), j);
      }
      if (accion !== 'elegir') return;
      const buscado = plano(valor);
      const opcion = Array.from(el.options).find((o) => plano(o.label) === buscado || plano(o.value) === buscado);
      palabras(el, j.motivos, opcion ? [opcion.label, opcion.value] : []);
      // El motivo puede ser solo la palabra: el destino hace falta igual.
      const form = formDe(el);
      if (j.motivos.size) destinos(form ? [form] : Array.from(document.forms), j);
    });
    return { ...salida, ref: referencia(el), descripcion: descripcion(el), ...juicio };
  }

  // foco describe quién recibiría una tecla y qué provocaría.
  function foco(tecla) {
    marcarSecretos();
    const salida = { ref: '', descripcion: '', riesgo: '', error: '' };
    let el = document.activeElement;
    while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
    if (!el || el === document.body || el === document.documentElement) {
      // Su texto cambia solo: aquí basta con distinguir el documento.
      return { ...salida, ref: `${marca}-pagina`, descripcion: 'la página (ningún elemento con foco)',
        ...juzgar((j) => alTeclear(null, tecla, j)) };
    }
    if (el.tagName === 'IFRAME' || el.tagName === 'FRAME') {
      return { ...salida, error: 'el foco está dentro de un marco incrustado y no se puede saber quién recibiría la tecla' };
    }
    return { ...salida, ref: referencia(el), descripcion: descripcion(el), visible: aLaVista(el), ...juzgar((j) => alTeclear(el, tecla, j)) };
  }

  const avisar = (el, ...tipos) => tipos.forEach((t) => el.dispatchEvent(new Event(t, { bubbles: true })));

  function rellenar(ref, texto, valor) {
    const { el, error } = resolver(ref, texto, SIRVE.escribir);
    if (error) return { error };
    if (el.readOnly) return { error: `${descripcion(el)} es de solo lectura` };
    valor = String(valor ?? '');
    el.focus();
    // Si la página mandó el foco a otra parte, escribir caería allí.
    if (document.activeElement !== el) return { error: `${descripcion(el)} no tomó el foco; no se escribió nada` };
    if (el.isContentEditable) {
      getSelection().selectAllChildren(el);
      // execCommand escribe como una persona y dispara input; los editores lo notan.
      const hecho = valor ? document.execCommand('insertText', false, valor) : document.execCommand('delete');
      if (!hecho) {
        el.textContent = valor;
        avisar(el, 'input');
      }
      return { error: '' };
    }
    if (el.matches(SECRETOS)) secretos.add(el);
    // El setter nativo: React y similares ignoran una asignación directa.
    const clase = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement : HTMLInputElement;
    Object.getOwnPropertyDescriptor(clase.prototype, 'value').set.call(el, valor);
    avisar(el, 'input', 'change');
    // El mensaje no repite el valor: podría ser una contraseña.
    if (valor && !el.value) return { error: `${descripcion(el)} no aceptó ese formato de valor` };
    return { error: '' };
  }

  function elegir(ref, texto, valor) {
    const { el, error } = resolver(ref, texto, SIRVE.elegir);
    if (error) return { error };
    const buscado = plano(valor);
    const opciones = Array.from(el.options);
    let halladas = opciones.filter((o) => plano(o.label) === buscado || plano(o.value) === buscado);
    if (halladas.length !== 1) {
      const lista = opciones.slice(0, 20).map((o) => `«${recortar(limpiar(o.label), 60)}»`).join(', ');
      const motivo = halladas.length ? 'coincide con varias opciones' : 'no es el nombre exacto de ninguna opción';
      return { error: `«${recortar(limpiar(valor), 60)}» ${motivo} de ${descripcion(el)}; hay: ${lista}` };
    }
    if (halladas[0].matches(':disabled')) return { error: 'esa opción está deshabilitada' };
    el.focus();
    // En una lista múltiple, reemplaza lo que hubiera elegido.
    for (const o of opciones) o.selected = o === halladas[0];
    avisar(el, 'input', 'change');
    return { error: '' };
  }

  function foto() {
    return { url: location.href, lineas: lineasVisibles().slice(0, MAX_FOTO).map((l) => recortar(l, MAX_FRAGMENTO)) };
  }

  // Lo que está en «de» y no en «en», contando repetidas.
  function resta(de, en) {
    const quedan = new Map();
    for (const l of en) quedan.set(l, (quedan.get(l) || 0) + 1);
    return de.filter((l) => {
      const n = quedan.get(l) || 0;
      if (n) quedan.set(l, n - 1);
      return !n;
    });
  }

  function cambios(antes) {
    const ahora = foto();
    const salida = [];
    if (antes?.url !== ahora.url) salida.push(`ahora en ${recortar(ahora.url, MAX_FRAGMENTO)}`);
    const viejas = antes?.lineas || [];
    for (const [titulo, signo, lista] of [
      ['Apareció:', '+', resta(ahora.lineas, viejas)],
      ['Se quitó:', '-', resta(viejas, ahora.lineas)],
    ]) {
      if (!lista.length) continue;
      salida.push(titulo, ...lista.slice(0, MAX_COINCIDENCIAS).map((l) => `${signo} ${l}`));
      if (lista.length > MAX_COINCIDENCIAS) salida.push(`(y ${lista.length - MAX_COINCIDENCIAS} líneas más)`);
    }
    return salida.join('\n') || 'sin cambios visibles';
  }

  // Cada proveedor deja un token en su campo cuando la persona lo resuelve.
  const CAPTCHAS = [
    { campo: 'g-recaptcha-response', es: (u) => /(^|\.)(google\.com|recaptcha\.net)$/.test(u.hostname) && u.pathname.startsWith('/recaptcha/') },
    { campo: 'h-captcha-response', es: (u) => /(^|\.)hcaptcha\.com$/.test(u.hostname) },
    { campo: 'cf-turnstile-response', es: (u) => u.hostname === 'challenges.cloudflare.com' },
  ];
  const resuelto = (campo) => Array.from(document.getElementsByName(campo)).some((e) => e.value);

  function captcha() {
    for (const marco of document.querySelectorAll('iframe[src]')) {
      let u;
      try { u = new URL(marco.src); } catch { continue; }
      const proveedor = CAPTCHAS.find((c) => c.es(u));
      // size=invisible es la insignia de la esquina: no pide nada a la persona.
      if (proveedor && visible(marco) && !/size=invisible/.test(u.search + u.hash) && !resuelto(proveedor.campo)) return true;
    }
    // Turnstile esconde su iframe en un shadow root cerrado: se mira su caja.
    return Array.from(document.getElementsByName('cf-turnstile-response')).some((e) => {
      const caja = e.parentElement;
      if (!caja || resuelto(e.name) || !visible(caja)) return false;
      const r = caja.getBoundingClientRect();
      return r.width >= 100 && r.height >= 50;
    });
  }

  // --- captura ---
  // La caja de un elemento en coordenadas de la página.
  function caja(ref) {
    const dato = porRef.get(ref);
    if (!dato || !dato.el.isConnected || firma(dato.el) !== dato.firma) return { error: VIEJA };
    if (!visible(dato.el)) return { error: `${descripcion(dato.el)} está oculto` };
    const r = dato.el.getBoundingClientRect();
    return { x: r.x + scrollX, y: r.y + scrollY, width: r.width, height: r.height, error: '' };
  }

  // Una contraseña mostrada como texto saldría en la foto: se vuelve a puntos
  // mientras se toma.
  const tapados = new Map(); // elemento → lo que tenía
  function tapar() {
    marcarSecretos();
    let marcos = 0;
    const poner = (e, propiedad, valor) => {
      if (tapados.has(e)) return;
      tapados.set(e, [propiedad, e.style.getPropertyValue(propiedad)]);
      e.style.setProperty(propiedad, valor, 'important');
    };
    const recorrer = (raiz) => {
      for (const e of raiz.querySelectorAll('*')) {
        if (e.shadowRoot) recorrer(e.shadowRoot);
        if (e.tagName === 'INPUT' && (secretos.has(e) || e.matches(SECRETOS))) poner(e, '-webkit-text-security', 'disc');
        // Dentro de un marco no se puede mirar: se oculta entero.
        if (e.tagName === 'IFRAME' && visible(e)) {
          marcos++;
          poner(e, 'visibility', 'hidden');
        }
      }
    };
    recorrer(document);
    return marcos;
  }
  function destapar() {
    for (const [e, [propiedad, antes]] of tapados) e.style.setProperty(propiedad, antes);
    tapados.clear();
    return true;
  }

  // El elemento de una referencia ya juzgada, para ponerle el archivo.
  const nodo = (ref) => porRef.get(ref)?.el;

  window.__lw = { nodo, caja, tapar, destapar, ver, buscar, html, localizar, comprobar, apuntar, foco, rellenar, elegir, foto, cambios, captcha };
})();
