package lector

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
)

var errInterna = errors.New("dirección interna: no se leen resultados de búsqueda que apunten a tu PC o tu red")

// cgnat es el rango compartido de los proveedores (RFC 6598); netip no lo
// cuenta como privado.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// clientePublico solo se conecta a direcciones de internet. Control corre con
// la IP ya resuelta y en cada salto, así que cubre redirecciones y nombres que
// apuntan a la propia PC.
func clientePublico() *http.Client {
	marcador := &net.Dialer{
		Timeout: timeoutDescarga,
		Control: func(_, direccion string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(direccion)
			if err != nil {
				return errInterna
			}
			ip := ap.Addr().Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || cgnat.Contains(ip) {
				return errInterna
			}
			return nil
		},
	}
	transporte := http.DefaultTransport.(*http.Transport).Clone()
	transporte.DialContext = marcador.DialContext
	transporte.Proxy = nil // con proxy, la IP que se miraría sería la del proxy
	return &http.Client{Timeout: timeoutDescarga, Transport: transporte}
}
