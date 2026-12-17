// Package servidor expone el lector y el navegador como herramientas MCP.
package servidor

import (
	"context"

	"lector-web/internal/lector"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EntradaLeer son los argumentos de la herramienta «leer». Las etiquetas
// `json:"..."` dan el nombre del campo en JSON; `jsonschema:"..."` su
// descripción para el modelo. omitempty los vuelve opcionales.
type EntradaLeer struct {
	URL          string `json:"url" jsonschema:"URL http o https de la página a leer"`
	MaxChars     int    `json:"max_chars,omitempty" jsonschema:"máximo de caracteres a devolver (por defecto 20000)"`
	ForzarRender bool   `json:"forzar_render,omitempty" jsonschema:"usar Chrome aunque la descarga simple traiga texto"`
}

const descripcionLeer = "Lee una página web pública y devuelve su contenido principal en Markdown. Ejecuta JavaScript si la página llega vacía; si trae solo la portada o falta contenido, repite con forzar_render (puede colgar páginas pesadas: si falla, usa navegar)."

// EntradaInvestigar son los argumentos de la herramienta «investigar».
type EntradaInvestigar struct {
	Consulta   string   `json:"consulta" jsonschema:"lo que se quiere averiguar, como se escribiría en un buscador"`
	MaxFuentes int      `json:"max_fuentes,omitempty" jsonschema:"cuántas páginas leer (por defecto 3, máximo 5)"`
	Otras      []string `json:"otras_consultas,omitempty" jsonschema:"hasta 3 formas más de preguntar lo mismo; se buscan a la vez y sin repetir fuentes"`
}

const descripcionInvestigar = "Busca en la web y devuelve de cada fuente los pasajes que responden, con su URL y fecha, en una sola llamada. Con otras_consultas se contrasta mejor. Úsala para preguntas abiertas; si ya tienes la URL, usa leer."

// Nuevo crea el servidor MCP con las herramientas «leer», «investigar» y «navegar».
func Nuevo(l *lector.Lector, n Navegador) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "lazarillo", Version: "0.1.0"}, nil)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "leer",
		Description: descripcionLeer,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in EntradaLeer) (*mcp.CallToolResult, any, error) {
		r, err := l.Leer(ctx, in.URL, lector.Opciones{MaxChars: in.MaxChars, ForzarRender: in.ForzarRender})
		if err != nil {
			// Con AddTool, un error devuelto llega al modelo como error de
			// herramienta (IsError), no rompe la conexión.
			return nil, nil, err
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: lector.Formatear(r)}},
		}, nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "investigar",
		Description: descripcionInvestigar,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in EntradaInvestigar) (*mcp.CallToolResult, any, error) {
		texto, err := l.Investigar(ctx, append([]string{in.Consulta}, in.Otras...), in.MaxFuentes)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: texto}}}, nil, nil
	})

	agregarNavegar(s, n)
	return s
}
