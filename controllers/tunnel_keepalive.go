// Copyright 2026 The casbin Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package controllers

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/casvisor/casvisor/object"
	"github.com/gorilla/websocket"
)

// A browser that was closed, went to sleep or lost its network often leaves
// no FIN behind a proxy, so the WebSocket of its session is pinged, and the
// session ends when nothing, not even a pong, came from the browser for a
// minute.
const (
	wsPingPeriod  = 20 * time.Second
	wsIdleTimeout = time.Minute
)

// activityConn notes when the browser last sent anything. Every byte counts,
// so a large clipboard message that takes minutes to arrive keeps it alive.
type activityConn struct {
	net.Conn
	lastRead atomic.Int64
}

func (c *activityConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.lastRead.Store(time.Now().UnixNano())
	}
	return n, err
}

type activityWriter struct {
	http.ResponseWriter
}

func (w activityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("the response does not implement http.Hijacker")
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		return nil, nil, err
	}
	return &activityConn{Conn: conn}, rw, nil
}

// keepAlive pings the browser of a connected session. It is called before
// the session starts reading the browser, which is what takes in the pongs.
func keepAlive(ws *websocket.Conn, sessionId string) {
	conn, ok := ws.UnderlyingConn().(*activityConn)
	if !ok {
		return
	}
	conn.lastRead.Store(time.Now().UnixNano())

	go func() {
		ticker := time.NewTicker(wsPingPeriod)
		defer ticker.Stop()
		for range ticker.C {
			err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsPingPeriod))
			if errors.Is(err, websocket.ErrCloseSent) || errors.Is(err, net.ErrClosed) {
				return
			}
			if time.Since(time.Unix(0, conn.lastRead.Load())) > wsIdleTimeout {
				_ = object.CloseSession(sessionId, Normal, "The browser stopped responding")
				_ = ws.Close()
				return
			}
		}
	}()
}
