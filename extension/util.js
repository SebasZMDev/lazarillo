// Utilidades compartidas, sin nada de chrome.*.

// conSenal espera una promesa, pero la abandona si se aborta la señal. La razón
// del aborto es siempre un texto en castellano que se puede mostrar.
export function conSenal(senal, promesa) {
  return new Promise((bien, mal) => {
    const abortar = () => mal(new Error(senal.reason));
    if (senal.aborted) abortar();
    else senal.addEventListener('abort', abortar, { once: true });
    promesa.then(bien, mal).finally(() => senal.removeEventListener('abort', abortar));
  });
}

export const esWeb = (url) => /^https?:\/\//i.test(url || '');

// Un nombre de host tal como lo daría new URL(…).hostname, o "" si lo escrito
// lleva algo más (esquema, puerto, ruta, comodines).
export function normalizarDominio(texto) {
  const d = String(texto || '').trim().toLowerCase();
  if (!d || /[\s/\\:@?#*%]/.test(d) || d.startsWith('.') || d.endsWith('.')) return '';
  try {
    return new URL(`http://${d}`).hostname;
  } catch {
    return '';
  }
}
