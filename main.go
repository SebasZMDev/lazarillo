// lector-web lee páginas web y devuelve Markdown limpio.
//
// Uso:
//
//	lector-web                    servidor MCP por stdio (lo lanza Claude Code)
//	lector-web leer <url> [--render]  imprime la página en consola
//	lector-web investigar <consulta>… busca y lee las primeras fuentes
//	lector-web puente                 sirve el puente con la extensión de Chrome
//	lector-web clave                  imprime la clave para la extensión
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"lector-web/internal/lector"
	"lector-web/internal/puente"
	"lector-web/internal/servidor"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const uso = `uso:
  lector-web                        servidor MCP por stdio
  lector-web leer <url> [--render]  imprime la página en Markdown
  lector-web investigar <consulta>… busca y lee las primeras fuentes
  lector-web puente                 sirve el puente con la extensión
  lector-web clave                  imprime la clave para la extensión`

func main() {
	// En modo servidor, stdout es el canal MCP: los logs van a stderr.
	log.SetOutput(os.Stderr)
	os.Exit(correr(os.Args[1:]))
}

// correr devuelve el código de salida; así los defer se ejecutan antes de
// os.Exit (que termina el programa sin ejecutarlos).
func correr(args []string) int {
	// Ctrl+C cancela el contexto y deja que se cierre Chrome.
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt)
	defer parar()

	r := lector.NuevoRenderizador()
	defer r.Cerrar()
	l := lector.Nuevo(lector.NuevoClienteHTTP(), r)

	switch {
	case len(args) == 0:
		if err := servidor.Nuevo(l, navegadorPerezoso{}).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
			log.Printf("servidor MCP: %v", err)
			return 1
		}
		return 0

	case args[0] == "leer" && (len(args) == 2 || (len(args) == 3 && args[2] == "--render")):
		res, err := l.Leer(ctx, args[1], lector.Opciones{ForzarRender: len(args) == 3})
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(lector.Formatear(res))
		return 0

	case args[0] == "investigar" && len(args) >= 2:
		// Cada argumento entre comillas es una consulta distinta.
		texto, err := l.Investigar(ctx, args[1:], 0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(texto)
		return 0

	case args[0] == "puente" && len(args) == 1:
		clave, err := leerClave()
		if err == nil {
			exe, _ := os.Executable() // si falla, no se vigila nada
			vivo, soltar := hastaQueCambie(ctx, exe, 2*time.Second)
			defer soltar()
			err = puente.Servir(vivo, puente.Direccion, clave)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		return 0

	case args[0] == "clave" && len(args) == 1:
		clave, err := leerClave()
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(clave)
		return 0

	default:
		fmt.Fprintln(os.Stderr, uso)
		return 2
	}
}
