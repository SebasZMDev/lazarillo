// Guarda la clave y los sitios sin confirmación, y muestra el estado.
import { normalizarDominio } from './util.js';

const campo = document.getElementById('clave');
const estado = document.getElementById('estado');

chrome.storage.local.get('clave').then(({ clave }) => { campo.value = clave || ''; });

document.getElementById('formulario').addEventListener('submit', async (e) => {
  e.preventDefault();
  await chrome.storage.local.set({ clave: campo.value.trim() });
});

const dominios = document.getElementById('dominios');
const aviso = document.getElementById('aviso');

chrome.storage.local.get('dominios').then((g) => { dominios.value = (g.dominios || []).join('\n'); });

document.getElementById('sitios').addEventListener('submit', async (e) => {
  e.preventDefault();
  const lineas = dominios.value.split('\n').map((l) => l.trim()).filter(Boolean);
  const malas = lineas.filter((l) => !normalizarDominio(l));
  if (malas.length) {
    aviso.textContent = `No se guardó. No son nombres de host: ${malas.join(', ')}`;
    return;
  }
  const lista = [...new Set(lineas.map(normalizarDominio))];
  await chrome.storage.local.set({ dominios: lista });
  dominios.value = lista.join('\n');
  aviso.textContent = 'Guardado.';
});

async function refrescar() {
  try {
    estado.textContent = await chrome.runtime.sendMessage('estado');
  } catch {
    estado.textContent = 'la extensión no responde';
  }
}
refrescar();
setInterval(refrescar, 1000);
