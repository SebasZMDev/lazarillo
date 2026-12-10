// Qué se descargó desde que la sesión empezó a usar el navegador. Chrome no
// dice qué pestaña inició una descarga: también salen las de la persona.
const CLAVE = 'inicios'; // en storage.session: {sesion: milisegundos}
const MAXIMO = 10;
const ESTADOS = { complete: 'completa', in_progress: 'en curso', interrupted: 'interrumpida' };

export function crearDescargas(chrome, { ahora = Date.now } = {}) {
  const leer = async () => (await chrome.storage.session.get(CLAVE))[CLAVE] || {};

  let escritura = Promise.resolve();

  // Dos sesiones pueden marcar a la vez: las escrituras van una tras otra.
  function marcar(sesion) {
    escritura = escritura.catch(() => {}).then(async () => {
      const inicios = await leer();
      if (!inicios[sesion]) await chrome.storage.session.set({ [CLAVE]: { ...inicios, [sesion]: ahora() } });
    });
    return escritura;
  }

  // Solo el host: la URL de una descarga suele llevar claves.
  const sitio = (url) => {
    try {
      return new URL(String(url).replace(/^blob:/, '')).hostname || '(local)';
    } catch {
      return '(desconocido)';
    }
  };

  async function listar(sesion) {
    const desde = (await leer())[sesion] || ahora();
    const halladas = await chrome.downloads.search({
      startedAfter: new Date(desde).toISOString(), orderBy: ['-startTime'], limit: MAXIMO,
    });
    if (!halladas.length) return 'no hay descargas desde que empezó esta sesión';
    return halladas.map((d) => {
      const nombre = d.filename.split(/[\\/]/).pop() || '(sin nombre aún)';
      const tamano = d.fileSize > 0 ? ` · ${Math.ceil(d.fileSize / 1024)} KB` : '';
      const linea = `${nombre} · ${ESTADOS[d.state] || d.state}${tamano} · de ${sitio(d.finalUrl || d.url)}`;
      return d.filename ? `${linea}\n  ${d.filename}` : linea;
    }).join('\n');
  }

  return { marcar, listar };
}
