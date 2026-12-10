package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHastaQueCambie(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lector-web.exe")
	if err := os.WriteFile(ruta, []byte("v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, parar := hastaQueCambie(context.Background(), ruta, 5*time.Millisecond)
	defer parar()
	select {
	case <-ctx.Done():
		t.Fatal("se canceló sin que cambiara")
	case <-time.After(50 * time.Millisecond):
	}
	if err := os.WriteFile(ruta, []byte("version 2"), 0o700); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("no se enteró del cambio")
	}
}
