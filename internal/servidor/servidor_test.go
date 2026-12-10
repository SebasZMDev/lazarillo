package servidor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"lector-web/internal/lector"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// conectar arranca el servidor y un cliente unidos en memoria (sin stdio).
func conectar(t *testing.T) *mcp.ClientSession {
	t.Helper()
	return conectarCon(t, &falso{})
}

// conectarCon es como conectar, con el puente que se le pase.
func conectarCon(t *testing.T, n Navegador) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	r := lector.NuevoRenderizador()
	t.Cleanup(func() { r.Cerrar() })
	srv := Nuevo(lector.Nuevo(lector.NuevoClienteHTTP(), r), n)

	tc, ts := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, ts, nil)
	if err != nil {
		t.Fatalf("conectar servidor: %v", err)
	}
	t.Cleanup(func() { ss.Close() })

	cliente := mcp.NewClient(&mcp.Implementation{Name: "prueba", Version: "0.0.1"}, nil)
	cs, err := cliente.Connect(ctx, tc, nil)
	if err != nil {
		t.Fatalf("conectar cliente: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func textoDe(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("el resultado no tiene contenido")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("contenido de tipo %T, quería *mcp.TextContent", res.Content[0])
	}
	return tc.Text
}

func TestServidor_ListaHerramientaLeer(t *testing.T) {
	cs := conectar(t)

	lista, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var leer *mcp.Tool
	for _, h := range lista.Tools {
		if h.Name == "leer" {
			leer = h
		}
	}
	if leer == nil {
		t.Fatal("no está la herramienta «leer»")
	}

	// El esquema llega como JSON; se decodifica solo lo que interesa.
	crudo, _ := json.Marshal(leer.InputSchema)
	var esquema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	if err := json.Unmarshal(crudo, &esquema); err != nil {
		t.Fatalf("esquema: %v", err)
	}
	for _, p := range []string{"url", "max_chars", "forzar_render"} {
		if _, ok := esquema.Properties[p]; !ok {
			t.Errorf("falta la propiedad %q en %s", p, crudo)
		}
	}
	if len(esquema.Required) != 1 || esquema.Required[0] != "url" {
		t.Errorf("required = %v, quería [url]", esquema.Required)
	}
}

func TestServidor_LeerDevuelveMarkdown(t *testing.T) {
	html, err := os.ReadFile("../../testdata/articulo.html")
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(html)
	}))
	defer web.Close()

	cs := conectar(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "leer",
		Arguments: map[string]any{"url": web.URL},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	texto := textoDe(t, res)
	if res.IsError {
		t.Fatalf("IsError = true: %s", texto)
	}
	if !strings.HasPrefix(texto, "[Contenido externo de ") || !strings.Contains(texto, "Guía de goroutines") {
		t.Errorf("texto inesperado:\n%s", texto)
	}
}

func TestServidor_ErrorEsErrorDeHerramienta(t *testing.T) {
	cs := conectar(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "leer",
		Arguments: map[string]any{"url": "ftp://x"},
	})
	if err != nil {
		t.Fatalf("debía ser error de herramienta, no de protocolo: %v", err)
	}
	if !res.IsError {
		t.Error("IsError = false, quería true")
	}
	if texto := textoDe(t, res); !strings.Contains(texto, "URL inválida") {
		t.Errorf("mensaje = %q, quería uno en español con «URL inválida»", texto)
	}
}
