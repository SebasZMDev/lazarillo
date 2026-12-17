# 🏮 Lazarillo

**Tu guía nocturno por la web.** Un servidor MCP y una extensión de Chrome para que un asistente de IA lea,
investigue y maneje la web **en tu propio navegador**, y te pida permiso antes de hacer algo que importa.

*An MCP server and Chrome extension that let an AI assistant read, research and operate the web in your own browser, asking first. Interface and docs are in Spanish.*

![Ventana de confirmación](docs/confirm.png)

## Qué hace

| Herramienta | Para qué |
|---|---|
| `leer` | Lee una página como Markdown limpio. Si necesita JavaScript, usa un Chrome oculto. |
| `investigar` | Busca en la web y devuelve los pasajes que responden, con su URL y fecha. |
| `navegar` | Maneja una pestaña de trabajo en tu Chrome: abrir, mirar, hacer clic, escribir, capturar, subir y cerrar. |

- **Pregunta antes de actuar.** Al pagar, enviar, publicar, borrar o subir, abre su propia ventana. Ni la página ni el asistente pueden pulsarla.
- **Gasta menos contexto.** El paso `texto` con `texto: "palabra"` devuelve solo los bloques que la mencionan.
- **Recoge lo que abre.** `cerrar` pausa el audio y el video, y cierra la pestaña.
- **No arrastra cuelgues.** Si una lectura vence, descarta el Chrome oculto y la siguiente empieza limpia.

## Cómo funciona

```
Asistente ──stdio──> lector-web (Go) ──127.0.0.1:47600──> Extensión de Chrome ──> tu pestaña
                        │
                        └── leer / investigar (no necesitan la extensión)
```

Un solo binario es el servidor MCP y el puente local, que arranca solo.

## Instalación (Windows)

Necesitas [Git](https://git-scm.com/), [Go](https://go.dev/dl/) 1.27+, Google Chrome 121+
(para `leer` e `investigar` también sirve Edge) y un cliente MCP como [Claude Code](https://claude.com/claude-code).

### 1. Descargar, compilar y registrar

```powershell
git clone https://github.com/SebasZMDev/lazarillo.git
cd lazarillo
go build -o lector-web.exe .
claude mcp add lazarillo --scope user -- "$PWD\lector-web.exe"
```

Reinicia Claude Code y escribe `/mcp`: debe salir **lazarillo**. Con esto ya funcionan `leer` e `investigar`.

### 2. La extensión (para `navegar`)

1. Abre `chrome://extensions` y activa el **Modo de desarrollador**.
2. Pulsa **Cargar descomprimida** y elige la carpeta `extension/`.
3. Saca tu clave de emparejamiento con `.\lector-web.exe clave`.
4. Haz clic en el ícono de Lazarillo, pega la clave y guarda. Dirá *conectada* cuando una sesión use `navegar`.

La clave es de cada computadora: no la compartas ni la subas a ningún lado.

> **Opera GX y otros navegadores Chromium:** la extensión debería poder cargarse desde `opera://extensions`,
> pero todavía **no está probado**.

### 3. La skill (opcional)

Le enseña a Claude Code a usar bien las tres herramientas:

```powershell
New-Item -ItemType Directory -Force "$HOME\.claude\skills" | Out-Null
Copy-Item -Recurse .\skill\lazarillo "$HOME\.claude\skills\"
```

### Subir archivos

Pon los archivos en la carpeta `lector-web-subidas` de tu usuario (o apunta `LECTOR_WEB_SUBIDAS` a otra).

### Actualizar

Cierra las sesiones que lo usan y corre:

```powershell
git pull
.\compilar.ps1   # guarda el binario anterior y lo restaura si la compilación falla
```

Después, recarga la extensión.

## Desde la terminal

```powershell
.\lector-web.exe leer https://example.com
.\lector-web.exe investigar "primera pregunta" "la misma con otras palabras"
```

## Seguridad

Las páginas que visitas no son de fiar, así que el diseño asume que alguna intentará dirigir al asistente.

- El contenido de la página va marcado como dato externo y con sangría, para que no imite la salida de la herramienta.
- La extensión ejecuta su script en un mundo aislado y vuelve a comprobar el elemento justo antes del clic.
- Las peticiones `DELETE` se bloquean hasta que las apruebas.
- Las subidas salen de una sola carpeta, rechazan rutas de red y siempre preguntan.
- Las páginas que abre `investigar` no pueden llegar a tu equipo ni a tu red local, redirecciones incluidas.
- Las capturas tapan los campos de contraseña y dejan en blanco los marcos incrustados.
- El asistente no resuelve CAPTCHAs.

### Límites conocidos

La ventana de confirmación es una red de seguridad, no una caja de arena:

- No detecta botones de JavaScript sin palabras de riesgo ni enlaces `GET` que borran cosas. Los `POST`, `PUT` y `PATCH` por `fetch` se avisan después del clic, no se bloquean.
- No actúa dentro de iframes ni de shadow DOM.
- Las capturas pueden mostrar otros datos personales de tus sesiones.
- `leer` acepta direcciones locales y de intranet a propósito.
- Un programa de tu equipo que tome el puerto 47600 antes que el puente podría capturar la clave.
- Chrome muestra su aviso de depuración mientras la extensión trabaja.
- Dos sesiones en la misma ventana pueden quitarse la pestaña activa.

## Desarrollo

```powershell
go test ./...                              # incluye pruebas que abren Chrome
go test -short ./...                       # sin Chrome
node --test extension/pruebas/*.test.js    # lógica de la extensión
```

| Ruta | Contenido |
|---|---|
| `internal/lector/` | Descarga, extracción a Markdown, render y búsqueda |
| `internal/servidor/` | Herramientas MCP |
| `internal/puente/` | Puente local entre servidor y extensión |
| `extension/` | Extensión Manifest V3 |
| `skill/` | Skill de buenas prácticas para Claude Code |

El proyecto se llama Lazarillo; el binario conserva su primer nombre, `lector-web`.

## Autor

[SebasZMDev](https://github.com/SebasZMDev). Proyecto de aprendizaje, desarrollado con asistencia de IA (Claude Code).

## Licencia

[MIT](LICENSE)
