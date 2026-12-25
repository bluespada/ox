// Package pprof serves net/http/pprof on loopback so a running ox can be
// profiled with go tool pprof.
package pprof

import (
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"strconv"
)

// Start serves pprof on 127.0.0.1:port and returns a function that shuts it down.
func Start(port int) (func(), error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("pprof: invalid port %d", port)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("pprof: listen: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{Handler: mux}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	return func() {
		_ = srv.Close()
		<-done
	}, nil
}
