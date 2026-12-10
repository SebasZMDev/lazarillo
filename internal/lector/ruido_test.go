package lector

import "testing"

func TestSinRuido(t *testing.T) {
	casos := map[string]string{
		`Antes ![foto (1)](https://c.test/a_(1).jpg) después`:                          "Antes  después",
		`Ver [Erasmo](https://es.test/wiki/Erasmo_%28x%29 "Erasmo (x)") ya`:            "Ver Erasmo ya",
		`autor[\[3\]](https://es.test#cite_note-3):`:                                   "autor:",
		"texto\n01. [↑](https://es.test#cite_ref-3) F. José, *Historia*, 1909.\nsigue": "texto\nsigue",
		`[![logo](https://c.test/l.png)](https://c.test) fin`:                          " fin",
		"un `[no](es enlace)` y a[i](x y z) en código":                                 "un `[no](es enlace)` y a[i](x y z) en código",
		`[**negrita**](https://a.test) y [a [b] c](https://a.test)`:                    "**negrita** y a [b] c",
	}
	for entra, quiere := range casos {
		if got := sinRuido(entra); got != quiere {
			t.Errorf("sinRuido(%q)\n  = %q\n quería %q", entra, got, quiere)
		}
	}
}
