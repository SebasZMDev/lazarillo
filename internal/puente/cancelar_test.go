package puente

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
)

// Si Claude ya recibió un error (o se fue), la extensión no debe seguir: una
// confirmación aprobada después ejecutaría a sus espaldas.
func TestAlRendirseElPuenteCancelaEnLaExtension(t *testing.T) {
	for _, caso := range []string{"tiempo agotado", "quien pidió se fue"} {
		t.Run(caso, func(t *testing.T) {
			p, s := montar(t)
			c := extensionFalsa(t, p, s)
			ctx, irse := context.WithCancel(contexto(t))
			defer irse()
			if caso == "tiempo agotado" {
				p.limite = 100 * time.Millisecond
			}
			go func() {
				req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/cmd",
					strings.NewReader(`{"id":"p1","sesion":"s","pasos":[{"accion":"ver"}]}`))
				req.Header.Set("Authorization", "Bearer "+claveBuena)
				if r, err := http.DefaultClient.Do(req); err == nil {
					r.Body.Close()
				}
			}()
			id := recibir(t, c).ID
			if caso == "quien pidió se fue" {
				irse()
			}
			var aviso map[string]string
			if err := wsjson.Read(contexto(t), c, &aviso); err != nil {
				t.Fatalf("no llegó el aviso: %v", err)
			}
			if aviso["tipo"] != "cancelar" || aviso["id"] != id {
				t.Fatalf("aviso = %v", aviso)
			}
		})
	}
}
