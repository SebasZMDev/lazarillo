// Package puente conecta el proceso MCP con la extensión de Chrome:
// MCP --HTTP /cmd--> puente --WebSocket /ext--> extensión.
package puente

// Mensajes que viajan como JSON. Las etiquetas `json:"..."` fijan el nombre de
// cada campo en el JSON; omitempty lo omite si está vacío. En Go, solo los
// campos que empiezan en mayúscula son visibles fuera del paquete.
//
// Por el WebSocket:
//   - extensión → puente: primero {"clave":"…"}. Por cada Pedido, tras cada paso
//     una Respuesta con "parcial": true y los Resultados acumulados, y al
//     terminar una Respuesta final sin "parcial".
//   - puente → extensión: {"tipo":"aceptada"} si la clave vale (si no, cierra
//     con el código 1008); Pedido; cada 20 s {"tipo":"ping"}, que no se contesta;
//     y {"tipo":"cancelar","id":…} cuando deja de esperar un Pedido.
//
// El puente cambia el ID del Pedido por uno propio mientras viaja (dos sesiones
// podrían usar el mismo); la extensión solo tiene que devolver el que recibió.

// Paso es una acción sobre la pestaña.
type Paso struct {
	Accion string `json:"accion" jsonschema:"abrir, ver, texto, captura, descargas, subir, buscar, clic, escribir, elegir, tecla, esperar o cerrar"`
	URL    string `json:"url,omitempty" jsonschema:"URL http o https (abrir)"`
	Ref    string `json:"ref,omitempty" jsonschema:"referencia de ver, p. ej. e12 (clic, escribir, elegir, captura)"`
	Texto  string `json:"texto,omitempty" jsonschema:"texto visible a buscar, esperar o sobre el que actuar; en texto, solo los bloques que lo mencionan"`
	Valor  string `json:"valor,omitempty" jsonschema:"lo que se escribe o elige; en subir, el archivo; en tecla, el nombre de la tecla"`
	Desde  int    `json:"desde,omitempty" jsonschema:"en texto: carácter desde el que seguir"`
}

// Pedido es un lote de pasos de una sesión de Claude.
type Pedido struct {
	ID     string `json:"id"`
	Sesion string `json:"sesion"`
	Pasos  []Paso `json:"pasos"`
}

// ResultadoPaso dice cómo fue un paso.
type ResultadoPaso struct {
	Accion string `json:"accion"`
	OK     bool   `json:"ok"`
	Salida string `json:"salida,omitempty"`
	HTML   string `json:"html,omitempty"`
	URL    string `json:"url,omitempty"` // en texto: la página leída
	Error  string `json:"error,omitempty"`
	Imagen []byte `json:"imagen,omitempty"` // captura en JPEG; viaja en base64
}

// Respuesta es la contestación a un Pedido.
type Respuesta struct {
	ID         string          `json:"id"`
	URL        string          `json:"url,omitempty"`
	Titulo     string          `json:"titulo,omitempty"`
	Resultados []ResultadoPaso `json:"resultados,omitempty"`
	Error      string          `json:"error,omitempty"`
	Parcial    bool            `json:"parcial,omitempty"` // avance, no es la contestación final
}
