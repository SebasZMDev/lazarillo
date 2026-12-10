// La ventana de confirmación. Todo lo que llega de la página se pone con
// textContent: nunca se interpreta como HTML.
const ESPERA_INICIAL = 500; // ignora lo que la persona ya estaba tecleando o pulsando

const id = new URLSearchParams(location.search).get('id');
const $ = (n) => document.getElementById(n);
const rechazar = $('rechazar');
const aprobar = $('aprobar');
let listo = false;
let datos = null;
let reloj;

// Cada vez que la ventana toma el foco vuelve la pausa.
function armar() {
  listo = false;
  aprobar.disabled = true;
  clearTimeout(reloj);
  reloj = setTimeout(() => {
    listo = true;
    aprobar.disabled = !datos; // sin saber qué se aprueba, no se puede aprobar
  }, ESPERA_INICIAL);
  rechazar.focus({ preventScroll: true });
}

for (const tipo of ['keydown', 'keyup']) {
  addEventListener(tipo, (e) => {
    if ((e.key === 'Enter' || e.key === ' ') && (!listo || e.repeat)) e.preventDefault();
  }, true);
}
addEventListener('focus', armar);

const contestar = (aprobado) => chrome.runtime.sendMessage({ tipo: 'confirmar-respuesta', id, aprobado });
rechazar.addEventListener('click', () => { if (listo) contestar(false); });
aprobar.addEventListener('click', (e) => { if (listo && datos && e.isTrusted) contestar(true); });

// Sin caracteres de control ni de dirección, que podrían disfrazar el texto.
const limpio = (s) => String(s || '').replace(/[\p{Cc}\p{Cf}]+/gu, ' ').slice(0, 600);

function mostrar(a) {
  const tecla = a.tecla === ' ' ? 'Espacio' : a.tecla;
  $('accion').textContent = {
    clic: 'hacer clic', tecla: `pulsar la tecla ${tecla}`, escribir: 'escribir en un campo',
    elegir: 'elegir en una lista', subir: 'subir un archivo de tu PC', peticion: 'permitir una petición que borra',
  }[a.tipo] || 'actuar en una página';
  $('bloqueada').hidden = a.tipo !== 'peticion';
  $('motivo').textContent = limpio(a.riesgo);
  let origen = '(desconocido)';
  try { origen = new URL(a.url).origin; } catch { /* se muestra «desconocido» */ }
  $('origen').textContent = origen;
  $('url').textContent = limpio(a.url);
  for (const [campo, valor] of [
    ['elemento', a.descripcion], ['visible', a.visible], ['valor', a.valor], ['envio', a.envio], ['destino', a.destino],
  ]) {
    $(`bloque-${campo}`).hidden = !valor;
    $(campo).textContent = limpio(valor);
  }
}

armar();
chrome.runtime.sendMessage({ tipo: 'confirmar-pedir', id }).then((a) => {
  if (!a) throw new Error('pedido desconocido');
  datos = a;
  mostrar(a);
  armar();
}).catch(() => { $('motivo').textContent = 'No se pudo leer el pedido: cierra esta ventana.'; });
