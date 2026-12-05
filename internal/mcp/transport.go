package mcp

import (
	"bufio"
	"context"
	"io"
	"net/http"
)

const maxMessageBytes = 1 << 20

// ServeStdio reads newline-delimited JSON-RPC messages from in and writes each
// response on its own line to out, until in closes or ctx ends.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64<<10), maxMessageBytes)
	writer := bufio.NewWriter(out)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		if reply := s.Handle(ctx, line); reply != nil {
			writer.Write(reply)
			writer.WriteByte('\n')
			if err := writer.Flush(); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

// HTTPHandler serves the Streamable HTTP transport in stateless JSON mode. A
// browser Origin header must match allowedOrigin, which protects local
// servers from DNS-rebinding pages.
func (s *Server) HTTPHandler(allowedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && origin != allowedOrigin {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodPost {
			// This server keeps no sessions and sends no server-initiated messages.
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessageBytes))
		if err != nil {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		reply := s.Handle(r.Context(), body)
		if reply == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(reply)
	})
}
