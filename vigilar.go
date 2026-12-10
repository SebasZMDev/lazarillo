package main

import (
	"context"
	"os"
	"time"
)

// hastaQueCambie devuelve un contexto que se cancela cuando el archivo cambia.
// Lo usa el puente: tras recompilar se cierra solo y el siguiente pedido arranca
// el nuevo.
func hastaQueCambie(padre context.Context, ruta string, cada time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancelar := context.WithCancel(padre)
	inicial, err := os.Stat(ruta)
	if err != nil {
		return ctx, cancelar
	}
	// «go» lanza la función en paralelo (una goroutine).
	go func() {
		reloj := time.NewTicker(cada)
		defer reloj.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-reloj.C:
				a, err := os.Stat(ruta)
				// Si falta un momento (se está compilando), se mira luego.
				if err == nil && (a.Size() != inicial.Size() || !a.ModTime().Equal(inicial.ModTime())) {
					cancelar()
					return
				}
			}
		}
	}()
	return ctx, cancelar
}
