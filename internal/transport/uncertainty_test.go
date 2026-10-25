package transport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
)

// A connection may report both bytes written and an error. The peer can have
// received the complete request even though WroteRequest reports that error.
type interruptedWriteConn struct{ net.Conn }

func (c *interruptedWriteConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if err == nil && bytes.HasSuffix(p[:n], []byte(`"}`)) {
		err = io.ErrClosedPipe
	}
	return n, err
}

func TestRequestWriteErrorsPreserveUncertainSideEffects(t *testing.T) {
	for _, size := range []int{16, 16384} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			peer, connection := net.Pipe()
			defer peer.Close()
			defer connection.Close()
			tr, err := newHTTPTransport("")
			if err != nil {
				t.Fatal(err)
			}
			tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
				return &interruptedWriteConn{Conn: connection}, nil
			}
			body := map[string]string{"value": strings.Repeat("x", size)}
			want, _ := json.Marshal(body)
			received := make(chan []byte, 1)
			go func() {
				req, err := http.ReadRequest(bufio.NewReader(peer))
				if err != nil {
					received <- nil
					return
				}
				data, _ := io.ReadAll(req.Body)
				_ = req.Body.Close()
				received <- data
			}()
			site := domain.Templates()[2].Site
			site.BaseURL = "http://fixture.invalid"
			session, err := openHTTP(site, domain.Credentials{Method: "cookie"}, tr, true)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var writeFailed atomic.Bool
			ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
				writeFailed.Store(info.Err != nil)
			}})
			_, err = session.Request(ctx, http.MethodPost, "/submit", body)
			if !errors.Is(err, port.ErrUncertain) {
				t.Fatalf("possibly applied POST became retryable: %v", err)
			}
			select {
			case data := <-received:
				if !bytes.Equal(data, want) {
					t.Fatal("fixture did not receive the full POST body")
				}
			case <-ctx.Done():
				t.Fatal("fixture did not receive the POST")
			}
			if size > 4096 && !writeFailed.Load() {
				t.Fatal("fixture did not exercise a request-body write failure")
			}
		})
	}
}

func TestConnectionFailureBeforeRequestIsRetryable(t *testing.T) {
	tr, err := newHTTPTransport("")
	if err != nil {
		t.Fatal(err)
	}
	dialErr := errors.New("fixture dial failed before any write")
	tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, dialErr
	}
	site := domain.Templates()[2].Site
	site.BaseURL = "http://fixture.invalid"
	session, err := openHTTP(site, domain.Credentials{Method: "cookie"}, tr, true)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	_, err = session.Request(context.Background(), http.MethodPost, "/submit", map[string]any{})
	if !errors.Is(err, dialErr) || errors.Is(err, port.ErrUncertain) {
		t.Fatalf("definitely unsent request lost its connection failure: %v", err)
	}
}
