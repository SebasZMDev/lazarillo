// La extensión sin empaquetar lee sus archivos del disco: si cambiaron, se
// recarga sola. Nunca con un pedido en curso.
export function crearRecarga({ leer, ocupada, recargar }) {
  let inicial;
  return async function revisar() {
    const ahora = await leer();
    inicial ??= ahora;
    if (ahora !== inicial && !ocupada()) recargar();
  };
}
