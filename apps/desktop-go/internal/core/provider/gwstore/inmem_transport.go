package gwstore

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

func sameGatewayOrigin(req *http.Request, baseURL string) bool {
	if req == nil || req.URL == nil || baseURL == "" {
		return false
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(req.URL.Scheme, u.Scheme) && strings.EqualFold(req.URL.Host, u.Host)
}

// roundTripInMemory dispatches req directly to handler without opening a loopback TCP socket,
// streaming the response body via io.Pipe so SSE chunks flush immediately.
func roundTripInMemory(handler http.Handler, req *http.Request) (*http.Response, error) {
	pr, pw := io.Pipe()
	headCh := make(chan *http.Response, 1)
	rw := &pipeResponseWriter{
		header: make(http.Header),
		pw:     pw,
		req:    req,
		headCh: headCh,
	}

	handlerCtx, cancelHandler := context.WithCancel(req.Context())
	reqCopy := req.Clone(handlerCtx)
	if reqCopy.Body == nil {
		reqCopy.Body = http.NoBody
	}
	if reqCopy.URL != nil && reqCopy.RequestURI == "" {
		reqCopy.RequestURI = reqCopy.URL.RequestURI()
	}

	go func() {
		defer func() {
			if reqCopy.Body != nil {
				_ = reqCopy.Body.Close()
			}
			if r := recover(); r != nil {
				rw.sendHead(http.StatusInternalServerError)
				_ = pw.CloseWithError(http.ErrAbortHandler)
				cancelHandler()
				return
			}
			rw.sendHead(http.StatusOK)
			if err := reqCopy.Context().Err(); err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			_ = pw.Close()
			cancelHandler()
		}()
		handler.ServeHTTP(rw, reqCopy)
	}()

	// Close the read side if the request context is cancelled so pending Reads unblock.
	ctx := req.Context()
	stopCancel := context.AfterFunc(ctx, func() {
		cancelHandler()
		if reqCopy.Body != nil {
			_ = reqCopy.Body.Close()
		}
		_ = pr.CloseWithError(ctx.Err())
		_ = pw.CloseWithError(ctx.Err())
	})

	select {
	case resp := <-headCh:
		resp.Body = &cancelClosingBody{
			ReadCloser: pr,
			stop:       stopCancel,
			cancel:     cancelHandler,
			closeReq: func() {
				if reqCopy.Body != nil {
					_ = reqCopy.Body.Close()
				}
			},
		}
		return resp, nil
	case <-ctx.Done():
		stopCancel()
		cancelHandler()
		if reqCopy.Body != nil {
			_ = reqCopy.Body.Close()
		}
		_ = pr.CloseWithError(ctx.Err())
		_ = pw.CloseWithError(ctx.Err())
		return nil, ctx.Err()
	}
}

type cancelClosingBody struct {
	io.ReadCloser
	once     sync.Once
	stop     func() bool
	cancel   context.CancelFunc
	closeReq func()
}

func (b *cancelClosingBody) Close() error {
	b.once.Do(func() {
		if b.stop != nil {
			b.stop()
		}
		if b.cancel != nil {
			b.cancel()
		}
		if b.closeReq != nil {
			b.closeReq()
		}
	})
	return b.ReadCloser.Close()
}

type pipeResponseWriter struct {
	mu          sync.Mutex
	header      http.Header
	pw          *io.PipeWriter
	req         *http.Request
	headCh      chan *http.Response
	wroteHeader bool
	status      int
}

func (w *pipeResponseWriter) Header() http.Header { return w.header }

func (w *pipeResponseWriter) sendHead(status int) {
	w.mu.Lock()
	if w.wroteHeader {
		w.mu.Unlock()
		return
	}
	w.wroteHeader = true
	w.status = status
	hdr := w.header.Clone()
	w.mu.Unlock()

	if status == 0 {
		status = http.StatusOK
	}
	resp := &http.Response{
		Status:        http.StatusText(status),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        hdr,
		ContentLength: -1,
		Request:       w.req,
	}
	w.headCh <- resp
}

func (w *pipeResponseWriter) WriteHeader(code int) {
	w.sendHead(code)
}

func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.sendHead(http.StatusOK)
	return w.pw.Write(p)
}

func (w *pipeResponseWriter) Flush() {
	w.sendHead(http.StatusOK)
}
