package main

import (
	"context"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
)

type tooMany struct{} // the key of what a connection past the limit carries

// limitConnections answers 503 to who connects past limit, and closes. A connection holds 20 to 30 KB for as long as it lives, also when it
// says nothing (docs/growth.md): without a limit, one too many ends the process, and with it all the others.
//
// The answer comes after the request was read. Closed before that, a device could see a broken connection in place of the 503.
func limitConnections(srv *http.Server, limit int) {
	var open atomic.Int64
	srv.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		return context.WithValue(ctx, tooMany{}, open.Add(1) > int64(limit))
	}
	srv.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			open.Add(-1)
		}
	}
	next := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if over, _ := r.Context().Value(tooMany{}).(bool); over {
			w.Header().Set("Connection", "close") // or it would keep the next place that is left
			if r.URL.Path != "/metrics" {         // full is when somebody needs to look
				askToComeBack(w)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// askToComeBack draws the time, so that 50,000 devices refused together do not come back in the same second.
func askToComeBack(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(minRetry+rand.IntN(maxRetry-minRetry+1)))
	reply(w, http.StatusServiceUnavailable, "try again later")
}
