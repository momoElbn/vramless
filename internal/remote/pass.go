package remote

import (
	"net/http"
	"net/http/httputil"
)

// PassOn has proxy answer r, also when the answer begins before r was passed on
// to its end. Go's server else closes what is left of r as the answer begins:
// the proxy's own request then fails, and the answer breaks off in the middle.
func PassOn(proxy *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).EnableFullDuplex() // without it, it is as before
	proxy.ServeHTTP(w, r)
}
